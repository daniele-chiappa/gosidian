// Package ldap authenticates web-login users against an external LDAP / Active
// Directory directory using a search-then-bind flow: bind as a service
// account, search for the user's DN, then re-bind as that DN with the supplied
// password. It exposes only Authenticate, and Decoy, the same round without
// a password for a login that does not go to the directory (IMP-250) —
// gosidian keeps its own account records (auto-provisioned on first LDAP
// login), so no attribute is read but those that say which entry it is.
package ldap

import (
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	goldap "github.com/go-ldap/ldap/v3"
)

// Config holds the [ldap] settings required to authenticate. UserFilter must
// contain exactly one %s placeholder for the (escaped) username.
type Config struct {
	URL          string
	StartTLS     bool
	SkipVerify   bool
	BindDN       string
	BindPassword string
	UserBaseDN   string
	UserFilter   string
}

// Client authenticates against a directory. Build with New; the zero value is
// not usable. A nil *Client is safe to call and reports "disabled".
type Client struct {
	cfg Config
	// open connects to the directory, with deadline for everything done on
	// the connection: dial, or a fake directory in the tests.
	open func(deadline time.Time) (dirConn, error)
}

// dirConn is what a login does on a connection to the directory.
type dirConn interface {
	Bind(username, password string) error
	UnauthenticatedBind(username string) error
	Search(*goldap.SearchRequest) (*goldap.SearchResult, error)
	Close() error
}

// New validates the config and returns a Client. It does not dial — connection
// errors surface lazily on Authenticate so a directory outage doesn't block
// startup (local auth keeps working).
func New(cfg Config) (*Client, error) {
	if cfg.URL == "" {
		return nil, errors.New("ldap: url required")
	}
	if _, _, _, err := endpoint(cfg.URL); err != nil {
		return nil, err
	}
	if cfg.UserBaseDN == "" {
		return nil, errors.New("ldap: user_base_dn required")
	}
	if cfg.UserFilter == "" {
		cfg.UserFilter = "(uid=%s)"
	}
	c := &Client{cfg: cfg}
	c.open = c.dial
	return c, nil
}

// timeout bounds a whole Authenticate or Decoy, both its connections: a
// login of a local account pays a round in the directory too (IMP-250), so
// a directory that does not answer must not hold it, and the two take the
// same time even then.
const timeout = 10 * time.Second

// endpoint gives the network and address of an ldap://, ldaps:// or
// ldapi:// URL (ldapi's socket path in the host, percent-encoded, as go-ldap
// reads it), and whether TLS starts with the connection (ldaps).
func endpoint(raw string) (network, addr string, isTLS bool, err error) {
	if len(raw) >= len("ldapi://") && strings.EqualFold(raw[:len("ldapi://")], "ldapi://") {
		host, _, _ := strings.Cut(raw[len("ldapi://"):], "/")
		path, err := url.PathUnescape(host)
		if err != nil {
			return "", "", false, fmt.Errorf("ldap: url %q: %w", raw, err)
		}
		if path == "" {
			path = "/var/run/slapd/ldapi"
		}
		return "unix", path, false, nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", "", false, fmt.Errorf("ldap: url %q: %w", raw, err)
	}
	port := u.Port()
	switch u.Scheme {
	case "ldap":
		if port == "" {
			port = "389"
		}
	case "ldaps":
		if port == "" {
			port = "636"
		}
	default:
		return "", "", false, fmt.Errorf("ldap: url %q: the scheme is not ldap, ldaps or ldapi", raw)
	}
	return "tcp", net.JoinHostPort(u.Hostname(), port), u.Scheme == "ldaps", nil
}

// dial connects with a deadline on the socket itself: it holds for every
// read and write on it, the TLS handshakes of ldaps:// and of StartTLS
// too, which go-ldap's request timeout does not cover.
func (c *Client) dial(deadline time.Time) (dirConn, error) {
	network, addr, isTLS, err := endpoint(c.cfg.URL)
	if err != nil {
		return nil, err
	}
	host, _, _ := net.SplitHostPort(addr)
	tlsCfg := &tls.Config{InsecureSkipVerify: c.cfg.SkipVerify, ServerName: host} //nolint:gosec // opt-in, dev-only
	d := &net.Dialer{Deadline: deadline}
	var nc net.Conn
	if isTLS {
		nc, err = tls.DialWithDialer(d, network, addr, tlsCfg)
	} else {
		nc, err = d.Dial(network, addr)
	}
	if err != nil {
		return nil, err
	}
	if err := nc.SetDeadline(deadline); err != nil {
		nc.Close()
		return nil, err
	}
	conn := goldap.NewConn(nc, isTLS)
	conn.Start()
	conn.SetTimeout(max(time.Until(deadline), time.Millisecond))
	if c.cfg.StartTLS && !isTLS {
		if err := conn.StartTLS(tlsCfg); err != nil {
			conn.Close()
			return nil, err
		}
	}
	return conn, nil
}

// errNotFound is a search that found no entry, or more than one.
var errNotFound = errors.New("ldap: user not found or ambiguous")

// Authenticate verifies username+password against the directory, and gives
// what tells the entry it found from any other (entryIDs). Transport/config
// failures are wrapped (so callers can log them) and kept distinct from a clean
// credential rejection; the login handler maps both to a generic 401 for the
// end user. A name the directory does not have
// pays the decoy bind, as Decoy does: the time does not tell (IMP-250).
func (c *Client) Authenticate(username, password string) (entry []string, err error) {
	if c == nil {
		return nil, errors.New("ldap: disabled")
	}
	if username == "" || password == "" {
		return nil, errors.New("ldap: empty credentials")
	}
	deadline := time.Now().Add(timeout)
	found, err := c.search(username, deadline)
	if errors.Is(err, errNotFound) {
		c.decoyBind(deadline)
		return nil, err
	}
	if err != nil {
		return nil, err
	}
	// Re-bind as the user on a fresh connection to verify the password.
	conn, err := c.open(deadline)
	if err != nil {
		return nil, fmt.Errorf("ldap: dial(user): %w", err)
	}
	defer conn.Close()
	if err := conn.Bind(found.DN, password); err != nil {
		return nil, errors.New("ldap: invalid credentials")
	}
	return entryIDs(found), nil
}

// entryAttributes hold the identifier a directory gives an entry once and
// for all, and lets nobody write: OpenLDAP's and most others' (RFC 4530),
// Active Directory's, 389 Directory Server's. The search asks for them by
// name: a directory does not return them otherwise.
var entryAttributes = []string{"entryUUID", "objectGUID", "nsUniqueId"}

// entryIDs are the identifiers of an entry, "<attribute>:<value>", the
// steadiest first: the attributes above that the directory gives, then
// "dn:<dn>", which an entry moved or renamed loses. The DN is always there,
// so an account that has it recorded is known when the directory begins to
// give an attribute.
func entryIDs(e *goldap.Entry) []string {
	var ids []string
	for _, name := range entryAttributes {
		raw := e.GetEqualFoldRawAttributeValue(name)
		value := strings.ToLower(strings.TrimSpace(string(raw)))
		if name == "objectGUID" {
			value = hex.EncodeToString(raw) // 16 bytes, not a text
		}
		if value != "" {
			ids = append(ids, name+":"+value)
		}
	}
	dn := e.DN
	if parsed, err := goldap.ParseDN(dn); err == nil {
		dn = parsed.String() // one spelling for the spaces and the escapes
	}
	return append(ids, "dn:"+strings.ToLower(dn))
}

// Decoy does what Authenticate does for username without its password, and
// without binding to its entry (IMP-250): the search, then the decoy bind.
// A login of a local account pays it, so its time is the time of a
// directory's name. Errors are left alone.
func (c *Client) Decoy(username string) {
	if c == nil || username == "" {
		return
	}
	deadline := time.Now().Add(timeout)
	if _, err := c.search(username, deadline); err != nil && !errors.Is(err, errNotFound) {
		return // the directory is away, as it is for a login
	}
	c.decoyBind(deadline)
}

// search binds as the service account (anonymous without bind_dn) and gives
// username's entry, with its identifiers. SizeLimit 2 so an ambiguous filter is
// rejected, as errNotFound.
func (c *Client) search(username string, deadline time.Time) (*goldap.Entry, error) {
	conn, err := c.open(deadline)
	if err != nil {
		return nil, fmt.Errorf("ldap: dial: %w", err)
	}
	defer conn.Close()
	if c.cfg.BindDN != "" {
		if err := conn.Bind(c.cfg.BindDN, c.cfg.BindPassword); err != nil {
			return nil, fmt.Errorf("ldap: service bind: %w", err)
		}
	}
	filter := fmt.Sprintf(c.cfg.UserFilter, goldap.EscapeFilter(username))
	res, err := conn.Search(goldap.NewSearchRequest(
		c.cfg.UserBaseDN, goldap.ScopeWholeSubtree, goldap.NeverDerefAliases,
		2, 0, false, filter, entryAttributes, nil,
	))
	if err != nil {
		return nil, fmt.Errorf("ldap: search: %w", err)
	}
	if len(res.Entries) != 1 {
		return nil, errNotFound
	}
	return res.Entries[0], nil
}

// decoyBind stands for the user's bind: on a fresh connection, the service
// account's bind, which checks a password as the user's does, or an
// anonymous one without bind_dn. It succeeds, so the directory counts no
// failure: a failed bind for every local login could feed a defence that
// blocks gosidian's address, and a bind to the user's entry its lockout.
func (c *Client) decoyBind(deadline time.Time) {
	conn, err := c.open(deadline)
	if err != nil {
		return
	}
	defer conn.Close()
	if c.cfg.BindDN != "" {
		_ = conn.Bind(c.cfg.BindDN, c.cfg.BindPassword)
		return
	}
	_ = conn.UnauthenticatedBind("")
}
