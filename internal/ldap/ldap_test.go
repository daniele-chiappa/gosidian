package ldap

import (
	"errors"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	goldap "github.com/go-ldap/ldap/v3"
)

// fakeDir is a directory that records what a login does on it.
type fakeDir struct {
	entries   map[string]string // username → DN
	passwords map[string]string // DN → password
	ops       []string
	deadlines []time.Time
	down      bool
}

type fakeConn struct{ d *fakeDir }

func (d *fakeDir) open(deadline time.Time) (dirConn, error) {
	d.ops = append(d.ops, "dial")
	d.deadlines = append(d.deadlines, deadline)
	if d.down {
		return nil, errors.New("connection refused")
	}
	return fakeConn{d}, nil
}

func (c fakeConn) Bind(dn, password string) error {
	c.d.ops = append(c.d.ops, "bind "+dn)
	if p, ok := c.d.passwords[dn]; ok && p == password {
		return nil
	}
	return errors.New("invalid credentials")
}

func (c fakeConn) UnauthenticatedBind(string) error {
	c.d.ops = append(c.d.ops, "anonymous bind")
	return nil
}

func (c fakeConn) Search(r *goldap.SearchRequest) (*goldap.SearchResult, error) {
	c.d.ops = append(c.d.ops, "search")
	res := &goldap.SearchResult{}
	for name, dn := range c.d.entries {
		if strings.Contains(r.Filter, "="+name+")") {
			e := &goldap.Entry{DN: dn}
			if slices.Contains(r.Attributes, "entryUUID") {
				e.Attributes = []*goldap.EntryAttribute{{Name: "entryUUID", ByteValues: [][]byte{[]byte(name + "-1")}}}
			}
			res.Entries = append(res.Entries, e)
		}
	}
	return res, nil
}

func (c fakeConn) Close() error { c.d.ops = append(c.d.ops, "close"); return nil }

const svc = "cn=svc,dc=example,dc=org"

func client(d *fakeDir, bindDN string) *Client {
	c := &Client{cfg: Config{URL: "ldap://dir", BindDN: bindDN, BindPassword: "svcpass", UserBaseDN: "ou=users,dc=example,dc=org", UserFilter: "(uid=%s)"}}
	c.open = d.open
	return c
}

func newDir() *fakeDir {
	return &fakeDir{
		entries:   map[string]string{"alice": "uid=alice,ou=users,dc=example,dc=org"},
		passwords: map[string]string{"uid=alice,ou=users,dc=example,dc=org": "alicepass", svc: "svcpass"},
	}
}

// Every round costs the same on the directory, whatever the name (IMP-250):
// two connections, two binds, a search. The decoy's second bind is the
// service account's, which succeeds: never the user's entry, whose lockout
// a wrong bind would feed, and no failure the directory could count.
func TestRounds_TheSameWhateverTheName(t *testing.T) {
	alice := "bind uid=alice,ou=users,dc=example,dc=org"
	for _, c := range []struct {
		name  string
		round func(*Client) error
		want  []string
		err   bool
	}{
		{"a directory's account, its password", func(c *Client) error { _, err := c.Authenticate("alice", "alicepass"); return err }, []string{"dial", "bind " + svc, "search", "close", "dial", alice, "close"}, false},
		{"a directory's account, a wrong password", func(c *Client) error { _, err := c.Authenticate("alice", "wrong"); return err }, []string{"dial", "bind " + svc, "search", "close", "dial", alice, "close"}, true},
		{"a name the directory does not have", func(c *Client) error { _, err := c.Authenticate("nobody", "wrong"); return err }, []string{"dial", "bind " + svc, "search", "close", "dial", "bind " + svc, "close"}, true},
		{"a local account's decoy, a name the directory has", func(c *Client) error { c.Decoy("alice"); return nil }, []string{"dial", "bind " + svc, "search", "close", "dial", "bind " + svc, "close"}, false},
		{"a local account's decoy", func(c *Client) error { c.Decoy("owner"); return nil }, []string{"dial", "bind " + svc, "search", "close", "dial", "bind " + svc, "close"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := newDir()
			err := c.round(client(d, svc))
			if (err != nil) != c.err {
				t.Errorf("err = %v", err)
			}
			if !slices.Equal(d.ops, c.want) {
				t.Errorf("ops %q, want %q", d.ops, c.want)
			}
			// One deadline for the whole round, both its connections.
			if len(d.deadlines) != 2 || !d.deadlines[0].Equal(d.deadlines[1]) || time.Until(d.deadlines[0]) > timeout {
				t.Errorf("deadlines %v", d.deadlines)
			}
		})
	}
}

// Without bind_dn the search is anonymous, and so is the decoy's bind.
func TestDecoy_Anonymous(t *testing.T) {
	d := newDir()
	client(d, "").Decoy("owner")
	if want := []string{"dial", "search", "close", "dial", "anonymous bind", "close"}; !slices.Equal(d.ops, want) {
		t.Errorf("ops %q, want %q", d.ops, want)
	}
}

// A directory that is away ends the round at its first dial, for a login
// and for a decoy alike.
func TestRounds_ADirectoryAway(t *testing.T) {
	d := newDir()
	d.down = true
	c := client(d, svc)
	if _, err := c.Authenticate("alice", "alicepass"); err == nil {
		t.Error("a login with the directory away")
	}
	c.Decoy("owner")
	if want := []string{"dial", "dial"}; !slices.Equal(d.ops, want) {
		t.Errorf("ops %q, want %q", d.ops, want)
	}
}

// A directory that accepts StartTLS and then says nothing ends at the
// deadline (from the review): go-ldap's request timeout does not cover
// the TLS handshake, and a local login, which pays a decoy round, waited
// with no end.
func TestDial_AStallAfterStartTLSEndsAtTheDeadline(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				buf := make([]byte, 512)
				n, err := conn.Read(buf)
				if err != nil || n < 5 {
					return
				}
				// LDAPMessage{id, ExtendedResponse{success, "", ""}}: the
				// request's id is its fifth byte, with short lengths.
				_, _ = conn.Write([]byte{0x30, 0x0c, 0x02, 0x01, buf[4], 0x78, 0x07, 0x0a, 0x01, 0x00, 0x04, 0x00, 0x04, 0x00})
				time.Sleep(time.Minute) // then nothing, not even the TLS hello
			}()
		}
	}()
	c, err := New(Config{URL: "ldap://" + l.Addr().String(), StartTLS: true, UserBaseDN: "dc=example,dc=org"})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	done := make(chan error, 1)
	go func() {
		conn, err := c.dial(time.Now().Add(300 * time.Millisecond))
		if conn != nil {
			conn.Close()
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Error("StartTLS without a handshake succeeded")
		}
		if d := time.Since(start); d > 3*time.Second {
			t.Errorf("ended after %s, want about the 300 ms deadline", d)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("still waiting 10 s after a deadline of 300 ms")
	}
}

func TestEndpoint(t *testing.T) {
	for raw, want := range map[string][3]string{
		"ldap://dir.example.org":               {"tcp", "dir.example.org:389", ""},
		"ldap://dir.example.org:1389":          {"tcp", "dir.example.org:1389", ""},
		"LDAPS://dir.example.org":              {"tcp", "dir.example.org:636", "tls"},
		"ldaps://[::1]:1636":                   {"tcp", "[::1]:1636", "tls"},
		"ldapi://%2Fvar%2Frun%2Fslapd%2Fldapi": {"unix", "/var/run/slapd/ldapi", ""},
		"ldapi:///":                            {"unix", "/var/run/slapd/ldapi", ""},
	} {
		network, addr, isTLS, err := endpoint(raw)
		tls := ""
		if isTLS {
			tls = "tls"
		}
		if err != nil || [3]string{network, addr, tls} != want {
			t.Errorf("%s: %s %s %v %v, want %v", raw, network, addr, isTLS, err, want)
		}
	}
	for _, raw := range []string{"cldap://dir", "http://dir", "dir:389"} {
		if _, err := New(Config{URL: raw, UserBaseDN: "dc=x"}); err == nil {
			t.Errorf("%s accepted", raw)
		}
	}
}

// The identifiers of an entry: what the directory gives for good first,
// whatever the case of the attribute's name, a binary one in hex, and the
// DN last, in one spelling.
func TestEntryIDs(t *testing.T) {
	attr := func(name, value string) *goldap.EntryAttribute {
		return &goldap.EntryAttribute{Name: name, ByteValues: [][]byte{[]byte(value)}}
	}
	for _, c := range []struct {
		name  string
		entry goldap.Entry
		want  []string
	}{
		{"OpenLDAP", goldap.Entry{DN: "uid=Alice, ou=Users,dc=example,dc=org", Attributes: []*goldap.EntryAttribute{attr("entryUUID", "6C3F0E2A-0000-4000-8000-0123456789AB")}},
			[]string{"entryUUID:6c3f0e2a-0000-4000-8000-0123456789ab", "dn:uid=alice,ou=users,dc=example,dc=org"}},
		{"Active Directory", goldap.Entry{DN: "CN=Alice Hill,CN=Users,DC=example,DC=org", Attributes: []*goldap.EntryAttribute{attr("objectGUID", "\x01\xff AB")}},
			[]string{"objectGUID:01ff204142", "dn:cn=alice hill,cn=users,dc=example,dc=org"}},
		{"another case, and two", goldap.Entry{DN: "uid=a", Attributes: []*goldap.EntryAttribute{attr("nsuniqueid", "9-8"), attr("entryuuid", "7")}},
			[]string{"entryUUID:7", "nsUniqueId:9-8", "dn:uid=a"}},
		{"no attribute, or an empty one", goldap.Entry{DN: "uid=a", Attributes: []*goldap.EntryAttribute{attr("entryUUID", " ")}}, []string{"dn:uid=a"}},
	} {
		if got := entryIDs(&c.entry); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// A login asks the directory for the identifiers, which it leaves out
// otherwise, and gives them.
func TestAuthenticate_GivesTheEntry(t *testing.T) {
	d := newDir()
	got, err := client(d, svc).Authenticate("alice", "alicepass")
	if want := []string{"entryUUID:alice-1", "dn:uid=alice,ou=users,dc=example,dc=org"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("%q, %v, want %q", got, err, want)
	}
}
