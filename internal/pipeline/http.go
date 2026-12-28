package pipeline

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/gosidian/gosidian/internal/jobs"
)

// maxResponseBytes caps what http.request and the LLM calls read.
const maxResponseBytes = 4 << 20

// allowed says whether the server may call u: http or https, and under
// one of the prefixes of [pipelines] http_allowlist. The scheme, the host
// and the port are the prefix's, whole; the path and the query begin with
// its own, once the path's .. are resolved.
func (e *Engine) allowed(u string) bool {
	pu, ok := webURL(u)
	if !ok {
		return false
	}
	for _, p := range e.cfg.HTTPAllowlist {
		pp, ok := webURL(p)
		if ok && pp.Scheme == pu.Scheme && origin(pp) == origin(pu) &&
			strings.HasPrefix(pu.RequestURI(), pp.RequestURI()) && strings.HasPrefix(resolved(pu), resolved(pp)) {
			return true
		}
	}
	return false
}

// webURL parses an http or https address without credentials.
func webURL(s string) (*url.URL, bool) {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return nil, false
	}
	return u, true
}

// origin is the host and the port of u, the scheme's own when it says none.
func origin(u *url.URL) string {
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	return net.JoinHostPort(strings.ToLower(u.Hostname()), port)
}

// resolved is the path of u as a server may read it: decoded, a backslash
// as a slash, the . and .. taken out.
func resolved(u *url.URL) string {
	p := path.Clean("/" + strings.ReplaceAll(u.Path, "\\", "/"))
	if strings.HasSuffix(u.Path, "/") && p != "/" {
		p += "/"
	}
	return p
}

// secretHeader is the context key of the header httpRequest put a secret in.
type secretHeader struct{}

// guardedClient follows a redirect only to an allowed address, and hands a
// secret to the host the request names or one under it, as net/http does
// with Authorization: it does not know of the other headers.
func guardedClient(e *Engine) *http.Client {
	return &http.Client{
		Timeout: 5 * time.Minute,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			if !e.allowed(req.URL.String()) {
				return fmt.Errorf("a redirect to %s, outside the allowlist", req.URL.Redacted())
			}
			if name, ok := req.Context().Value(secretHeader{}).(string); ok {
				from, to := strings.ToLower(via[0].URL.Hostname()), strings.ToLower(req.URL.Hostname())
				if to != from && !strings.HasSuffix(to, "."+from) {
					req.Header.Del(name)
				}
			}
			return nil
		},
	}
}

// retryable turns an answer that says "later" into a RetryAfter, of at most
// [pipelines] max_retry_after: what every node that calls a service itself
// waits by, http.request and the llm ones.
func (e *Engine) retryable(resp *http.Response, err error) error {
	if resp == nil || (resp.StatusCode != http.StatusTooManyRequests && resp.StatusCode != http.StatusServiceUnavailable) {
		return err
	}
	after, most := 30*time.Second, e.cfg.MaxRetryAfter
	// A number too large for an int comes back as the largest one.
	if s, _ := strconv.Atoi(resp.Header.Get("Retry-After")); s > 0 {
		after = time.Duration(min(s, int(most/time.Second)+1)) * time.Second
	}
	return RetryAfter{After: min(after, most), Err: err}
}

func httpRequest(ctx context.Context, env *Env, with map[string]any) (any, error) {
	u, err := required(with, "url")
	if err != nil {
		return nil, err
	}
	if !env.Engine.allowed(u) {
		return nil, fmt.Errorf("url %q is not among the addresses the server may call ([pipelines] http_allowlist)", u)
	}
	method := strings.ToUpper(str(with, "method"))
	if method == "" {
		method = http.MethodGet
	}
	var body io.Reader
	ctype := ""
	if j, ok := with["json"]; ok {
		b, err := json.Marshal(j)
		if err != nil {
			return nil, fmt.Errorf("with.json: %w", err)
		}
		body, ctype = bytes.NewReader(b), "application/json"
	} else if s := str(with, "body"); s != "" {
		body, ctype = strings.NewReader(s), "text/plain; charset=utf-8"
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return nil, err
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	if h, ok := with["headers"].(map[string]any); ok {
		for k, v := range h {
			req.Header.Set(k, render(v))
		}
	}
	if s := str(with, "secret_header"); s != "" {
		// A header whose value is a secret: "Authorization=api_key" sends
		// the secret api_key, never written in the note.
		name, secret, ok := cutSecretHeader(s)
		if !ok {
			return nil, errors.New("with.secret_header is Header=secret_name")
		}
		if env.Engine.secrets == nil {
			return nil, errNoSecrets
		}
		v, err := env.Engine.secrets.GetFor(env.Project, secret, env.Run.Created)
		if err != nil {
			return nil, err
		}
		req.Header.Set(name, v)
		req = req.WithContext(context.WithValue(ctx, secretHeader{}, name))
	}
	resp, err := env.Engine.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxResponseBytes {
		return nil, fmt.Errorf("the answer is larger than %d bytes", maxResponseBytes)
	}
	out := map[string]any{"status": float64(resp.StatusCode), "headers": flatHeaders(resp.Header)}
	var j any
	if strings.Contains(resp.Header.Get("Content-Type"), "json") && json.Unmarshal(data, &j) == nil {
		out["json"] = j
	} else {
		out["body"] = string(data)
	}
	if resp.StatusCode >= 400 && !truthy(with["accept_errors"]) {
		return nil, env.Engine.retryable(resp, fmt.Errorf("%s %s answered %d", method, req.URL.Redacted(), resp.StatusCode))
	}
	return out, nil
}

func flatHeaders(h http.Header) map[string]any {
	out := map[string]any{}
	for k, v := range h {
		out[strings.ToLower(k)] = strings.Join(v, ", ")
	}
	return out
}

// RunSummary is what a callback receives when a run ends.
type RunSummary struct {
	Run      string            `json:"run"`
	Pipeline string            `json:"pipeline"`
	Project  string            `json:"project"`
	Status   jobs.Status       `json:"status"`
	Error    string            `json:"error,omitempty"`
	Started  time.Time         `json:"started,omitzero"`
	Finished time.Time         `json:"finished,omitzero"`
	Steps    map[string]string `json:"steps"`
	// Answer is the output of the node the pipeline names as its answer,
	// when it ended done (IMP-191).
	Answer any `json:"answer,omitempty"`
}

// Summary is a run's summary.
func Summary(run jobs.Run, steps []jobs.Step) RunSummary {
	s := RunSummary{Run: run.ID, Pipeline: run.Ref, Project: run.Project, Status: run.Status, Error: run.Error,
		Started: run.Started, Finished: run.Finished, Steps: map[string]string{}}
	for _, st := range steps {
		s.Steps[st.Name] = string(st.Status)
	}
	if a, ok := AnswerOf(run, steps); ok {
		s.Answer = a
	}
	return s
}

func (e *Engine) callback(run jobs.Run, steps []jobs.Step) error {
	if !e.allowed(run.CallbackURL) {
		return errors.New("the address is no longer in the allowlist")
	}
	b, _ := json.Marshal(Summary(run, steps))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, run.CallbackURL, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := e.client.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("it answered %d", resp.StatusCode)
	}
	return nil
}
