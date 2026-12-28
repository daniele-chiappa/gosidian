package insights

import (
	"bufio"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gosidian/gosidian/internal/clock/clocktest"
	"github.com/gosidian/gosidian/internal/index"
	"github.com/gosidian/gosidian/internal/vault"
)

func newDigester(t *testing.T, cfg DigestConfig) (*Digester, *vault.Vault, *index.Index) {
	t.Helper()
	v := vault.New(t.TempDir())
	idx, err := index.Open(filepath.Join(t.TempDir(), "idx.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { idx.Close() })
	return New(v, idx, cfg, nil), v, idx
}

func seedInsight(t *testing.T, v *vault.Vault, idx *index.Index, path, content string) {
	t.Helper()
	if err := v.Save(path, []byte(content)); err != nil {
		t.Fatal(err)
	}
	note, err := v.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := idx.Upsert(index.NoteDoc{
		Path:    note.Path,
		Title:   note.Title,
		Body:    string(note.Content),
		ModTime: note.ModTime.Unix(),
		Size:    note.Size,
	}); err != nil {
		t.Fatal(err)
	}
}

func pendingNote(title string) string {
	return "---\ntitle: " + title + "\ntags: [insights, type:insight, status:pending]\ntype: insight\nstatus: pending\n---\n\n# " + title + "\n"
}

func TestDigest_CompileWritesNote(t *testing.T) {
	d, v, idx := newDigester(t, DigestConfig{Project: "insights"})
	seedInsight(t, v, idx, "insights/2026-06-08-a-aaaa.md", pendingNote("Aaa"))
	seedInsight(t, v, idx, "insights/2026-06-08-b-bbbb.md", pendingNote("Bbb"))
	// An already-triaged insight (status:done) must not be counted.
	seedInsight(t, v, idx, "insights/2026-06-07-c-cccc.md",
		"---\ntitle: Ccc\ntags: [insights, type:insight, status:done]\ntype: insight\nstatus: done\n---\n\n# Ccc\n")

	path, count, err := d.Compile(time.Date(2026, 6, 8, 10, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("expected 2 pending, got %d", count)
	}
	if path != "insights/digest-2026-06-08.md" {
		t.Fatalf("unexpected digest path: %s", path)
	}
	note, err := v.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	body := string(note.Content)
	for _, want := range []string{"# Insights digest — 2026-06-08", "Aaa", "Bbb", "type: doc"} {
		if !strings.Contains(body, want) {
			t.Errorf("digest missing %q\n%s", want, body)
		}
	}
	if strings.Contains(body, "Ccc") {
		t.Errorf("triaged insight leaked into digest:\n%s", body)
	}
}

func TestDigest_CompileEmptyNoop(t *testing.T) {
	d, _, _ := newDigester(t, DigestConfig{Project: "insights"})
	path, count, err := d.Compile(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if count != 0 || path != "" {
		t.Errorf("empty pending set should write nothing, got path=%q count=%d", path, count)
	}
}

func TestDigest_RunNoEmailWhenUnconfigured(t *testing.T) {
	// SMTP host empty → Run compiles the note but never tries to email
	// (so the test does not hang on a network dial).
	d, v, idx := newDigester(t, DigestConfig{Project: "insights", NotifyEmail: "x@example.com"})
	seedInsight(t, v, idx, "insights/2026-06-08-a-aaaa.md", pendingNote("A"))
	d.Run(time.Date(2026, 6, 8, 10, 0, 0, 0, time.UTC))
	if _, err := v.Load("insights/digest-2026-06-08.md"); err != nil {
		t.Errorf("digest note not written by Run: %v", err)
	}
}

// The digest is named and dated with the day of the server's zone
// (IMP-208): past midnight in Rome, the 9th.
func TestDigest_CompileNoteZone(t *testing.T) {
	clocktest.Rome(t)
	d, v, idx := newDigester(t, DigestConfig{Project: "insights"})
	seedInsight(t, v, idx, "insights/2026-06-08-a-aaaa.md", pendingNote("Aaa"))
	path, _, err := d.Compile(time.Date(2026, 6, 8, 22, 30, 0, 0, time.UTC))
	if err != nil || path != "insights/digest-2026-06-09.md" {
		t.Fatalf("path = %s, %v", path, err)
	}
	if note, err := v.Load(path); err != nil || !strings.Contains(string(note.Content), "\ncreated: 2026-06-09\n") {
		t.Errorf("digest: %v", err)
	}
}

// A mail server that takes the connection and says nothing ends the email
// at its deadline: the digests go on.
func TestDigest_EmailMuteServer(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	d, _, _ := newDigester(t, DigestConfig{NotifyEmail: "ann@example.com",
		SMTP: SMTPConfig{Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, From: "gosidian@example.com"}})
	d.emailTimeout = 200 * time.Millisecond
	done := make(chan error, 1)
	go func() { done <- d.email(1, "p/digest.md") }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("sent to a server that says nothing")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still waiting for the server")
	}
}

// The email as a server receives it.
func TestDigest_Email(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	got := make(chan string, 1)
	go func() {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		r := bufio.NewReader(conn)
		var all strings.Builder
		say := func(s string) { _, _ = conn.Write([]byte(s + "\r\n")) }
		say("220 mail.example.com ESMTP")
		data := false
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				got <- all.String()
				return
			}
			all.WriteString(line)
			switch line = strings.TrimSpace(line); {
			case data && line == ".":
				data = false
				say("250 taken")
			case data:
			case line == "DATA":
				data = true
				say("354 go on")
			case line == "QUIT":
				say("221 bye")
				got <- all.String()
				return
			default:
				say("250 ok")
			}
		}
	}()
	d, _, _ := newDigester(t, DigestConfig{NotifyEmail: "ann@example.com",
		SMTP: SMTPConfig{Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, From: "gosidian@example.com"}})
	if err := d.email(3, "p/digest.md"); err != nil {
		t.Fatal(err)
	}
	mail := <-got
	for _, want := range []string{"MAIL FROM:<gosidian@example.com>", "RCPT TO:<ann@example.com>", "Subject: gosidian: 3 self-improvement", "p/digest.md"} {
		if !strings.Contains(mail, want) {
			t.Errorf("no %q in %q", want, mail)
		}
	}
}
