package v1

import (
	"compress/gzip"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

// gzipMinBytes is the size from which a JSON answer goes compressed: below
// it the gzip header and the CPU cost more than they save.
const gzipMinBytes = 8 << 10

var gzipWriters = sync.Pool{New: func() any {
	w, _ := gzip.NewWriterLevel(io.Discard, gzip.DefaultCompression)
	return w
}}

// gzipJSON compresses a JSON answer of gzipMinBytes or more for a client
// that takes gzip (IMP-225): the server compressed none, and the tree a web
// UI asks for at each write went out as 287 KB, 26 in gzip. It holds the
// first bytes of a JSON answer to decide, and lets anything else through as
// it is written: the events stream with its flushes, downloads and files,
// an answer with its own length or encoding, a 304.
func gzipJSON(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead || !AcceptsGzip(r.Header.Get("Accept-Encoding")) {
			next.ServeHTTP(w, r)
			return
		}
		g := &gzipWriter{ResponseWriter: w}
		defer g.finish()
		next.ServeHTTP(g, r)
	})
}

// AcceptsGzip reports whether an Accept-Encoding header takes gzip, as RFC
// 9110 (12.5.3) reads it: gzip with a weight above zero, or, when the
// header does not name gzip, * with one. So "gzip;q=0, *" refuses it. The
// JSON answers and the web UI's files read the header with it alike
// (IMP-249).
func AcceptsGzip(header string) bool {
	star := false
	for _, part := range strings.Split(header, ",") {
		coding, params, _ := strings.Cut(part, ";")
		switch strings.ToLower(strings.TrimSpace(coding)) {
		case "gzip":
			return weighs(params)
		case "*":
			star = weighs(params)
		}
	}
	return star
}

// weighs reports whether a coding's parameters give it a weight above
// zero: without a q, or with one that does not parse, it weighs 1.
func weighs(params string) bool {
	for _, p := range strings.Split(params, ";") {
		name, v, _ := strings.Cut(strings.ReplaceAll(p, " ", ""), "=")
		if strings.EqualFold(name, "q") {
			q, err := strconv.ParseFloat(v, 64)
			return err != nil || q > 0
		}
	}
	return true
}

const (
	gzUndecided   = iota
	gzPlain       // passed through as written
	gzHolding     // a JSON answer still under gzipMinBytes
	gzCompressing // in gzip
)

type gzipWriter struct {
	http.ResponseWriter
	status int
	mode   int
	held   []byte
	gz     *gzip.Writer
}

func (g *gzipWriter) WriteHeader(code int) {
	if g.mode != gzUndecided {
		return
	}
	g.status = code
	h := g.Header()
	if code < http.StatusOK || code == http.StatusNoContent || code == http.StatusNotModified ||
		!strings.HasPrefix(h.Get("Content-Type"), "application/json") ||
		h.Get("Content-Encoding") != "" || h.Get("Content-Length") != "" || h.Get("Content-Range") != "" {
		g.mode = gzPlain
		g.ResponseWriter.WriteHeader(code)
		return
	}
	h.Add("Vary", "Accept-Encoding")
	g.mode = gzHolding
}

func (g *gzipWriter) Write(p []byte) (int, error) {
	if g.mode == gzUndecided {
		g.WriteHeader(http.StatusOK)
	}
	switch g.mode {
	case gzPlain:
		return g.ResponseWriter.Write(p)
	case gzCompressing:
		return g.gz.Write(p)
	}
	if len(g.held)+len(p) < gzipMinBytes {
		g.held = append(g.held, p...)
		return len(p), nil
	}
	// Large enough: what is held, then p as it is, without a copy (a JSON
	// answer comes in one write).
	if err := g.compress(); err != nil {
		return 0, err
	}
	if _, err := g.gz.Write(p); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (g *gzipWriter) compress() error {
	h := g.Header()
	h.Set("Content-Encoding", "gzip")
	h.Del("Content-Length")
	g.ResponseWriter.WriteHeader(g.status)
	g.gz = gzipWriters.Get().(*gzip.Writer)
	g.gz.Reset(g.ResponseWriter)
	g.mode = gzCompressing
	held := g.held
	g.held = nil
	if len(held) == 0 {
		return nil
	}
	_, err := g.gz.Write(held)
	return err
}

// sendHeld sends a held answer as it is.
func (g *gzipWriter) sendHeld() {
	g.mode = gzPlain
	g.ResponseWriter.WriteHeader(g.status)
	if len(g.held) > 0 {
		_, _ = g.ResponseWriter.Write(g.held)
	}
	g.held = nil
}

// Flush sends what is written so far: a handler that flushes wants it out.
func (g *gzipWriter) Flush() {
	switch g.mode {
	case gzHolding:
		g.sendHeld()
	case gzCompressing:
		_ = g.gz.Flush()
	}
	if f, ok := g.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (g *gzipWriter) finish() {
	switch g.mode {
	case gzHolding:
		g.sendHeld()
	case gzCompressing:
		_ = g.gz.Close()
		g.gz.Reset(io.Discard)
		gzipWriters.Put(g.gz)
	}
}

// Unwrap lets http.ResponseController reach the connection.
func (g *gzipWriter) Unwrap() http.ResponseWriter { return g.ResponseWriter }
