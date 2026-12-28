package chatbot

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func (f *fakePlugins) count(tool string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c.tool == tool {
			n++
		}
	}
	return n
}

// A bot refused a secret it had leaves its plugin at once, or who holds the
// value would go on chatting until the plugin restarts; it comes back, with
// the same run token, once the secret is its project's again.
func TestService_ASecretTakenAway(t *testing.T) {
	s, _, pl, tok, sec := newService(t)
	ctx := context.Background()
	const note = "p/bots/assistente.md"
	s.Reconcile(ctx)
	if st, _ := s.Status(note); !st.Configured {
		t.Fatalf("not configured: %+v", st)
	}
	sec["chat-firma"] = "q:invented"
	s.Reconcile(ctx)
	st, _ := s.Status(note)
	if st.Configured || !strings.Contains(st.Error, "access.signed") || strings.Contains(st.Error, "invented") {
		t.Errorf("refused: %+v", st)
	}
	if c := pl.last(ToolRemove); c.plugin != "chat" || c.args["bot"] != "assistente" || c.meta["gosidian/project"] != "p" {
		t.Errorf("chat_remove: %+v", c)
	}
	s.Reconcile(ctx)
	if n := pl.count(ToolRemove); n != 1 {
		t.Errorf("chat_remove called %d times for a bot out already", n)
	}
	sec["chat-firma"] = "p:invented"
	s.Reconcile(ctx)
	if st, _ := s.Status(note); !st.Configured || tok.created != 1 {
		t.Errorf("given back: %+v, %d run tokens", st, tok.created)
	}
	// A plugin that does not answer is asked again when it does.
	sec["chat-firma"] = "q:invented"
	pl.mu.Lock()
	pl.down = true
	pl.mu.Unlock()
	s.Reconcile(ctx)
	if st, _ := s.Status(note); st.Configured || !st.NotReady {
		t.Errorf("a bot still in a plugin that is down: %+v", st)
	}
	pl.mu.Lock()
	pl.down = false
	pl.mu.Unlock()
	if !s.Lost(ctx) {
		t.Error("the plugin answers: the bot is not looked at again")
	}
	s.Reconcile(ctx)
	if st, _ := s.Status(note); st.NotReady || pl.count(ToolRemove) != 3 {
		t.Errorf("not taken out: %+v, %d calls", st, pl.count(ToolRemove))
	}
}

func TestSpec_SecretProblems(t *testing.T) {
	s, _, _ := FromNote("p/bots/assistente.md", []byte(bot))
	got := s.SecretProblems(func(name string) error {
		if name == "chat-sito" {
			return errors.New("not yours")
		}
		return nil
	})
	if len(got) != 1 || got[0].Msg != "access.keys, sito: not yours" {
		t.Errorf("%+v", got)
	}
	if got := s.SecretProblems(func(string) error { return errors.New("no") }); len(got) != 2 {
		t.Errorf("the signed secret too: %+v", got)
	}
}
