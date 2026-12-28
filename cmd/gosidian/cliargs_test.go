package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A command line gosidian does not understand ends with exit code 2 and
// names what it did not take, and the command meant when one is close: a
// misspelt command started a server, and most commands left out what they
// did not know.
func TestCLI_RefusesWhatItDoesNotKnow(t *testing.T) {
	for _, c := range []struct {
		args string
		want []string
	}{
		{"tokne list", []string{`unknown command "tokne"`, `did you mean "token"?`}},
		{"import --from a --to b", []string{`unknown command "import"`, `did you mean "import-vault"?`}},
		{"serve", []string{`unknown command "serve"`, "the commands are healthcheck, import-vault, mirror, pipeline, plugin, secret, token, user, version"}},
		{"--vault VAULT token list", []string{`"token" after an option`, "gosidian token"}},
		{"--vault VAULT notes", []string{`unexpected argument "notes"`}},
		{"--vault VAULT -", []string{`unexpected argument "-"`}},
		{"--valut VAULT", []string{"-valut"}},
		{"version now", []string{`unexpected argument "now"`}},
		{"healthcheck now", []string{`unexpected argument "now"`}},
		{"import-vault --from VAULT --to VAULT/x all", []string{`unexpected argument "all"`}},
		{"token lst", []string{`unknown token action "lst"`, `did you mean "list"?`, "Usage: gosidian token"}},
		{"token list all", []string{`token list: unexpected argument "all"`}},
		{"token revoke a b", []string{`token revoke: unexpected argument "b"`}},
		{"token revoke a --id b", []string{`token revoke: unexpected argument "a"`}},
		{"token opt-in a b", []string{`unexpected argument "b"`}},
		{"user ad", []string{`unknown user action "ad"`, `did you mean "add"?`}},
		{"user list all", []string{`unexpected argument "all"`}},
		{"user status now", []string{`unexpected argument "now"`}},
		{"user disable ada", []string{`unexpected argument "ada"`}},
		{"user totp-reset ada", []string{`unexpected argument "ada"`}},
		{"mirror synk", []string{`did you mean "sync"?`}},
		{"mirror purge work", []string{`mirror purge: unexpected argument "work"`}},
		{"secret lst", []string{`unknown secret action "lst"`}},
		{"secret list all", []string{`unexpected argument "all"`}},
		{"secret set a b", []string{`unexpected argument "b"`}},
		{"pipeline tokens list", []string{`unknown pipeline action "tokens"`, `did you mean "token"?`}},
		{"pipeline token lst", []string{`unknown pipeline token action "lst"`}},
		{"pipeline token list all", []string{`unexpected argument "all"`}},
		{"plugin lst", []string{`unknown plugin action "lst"`}},
		{"plugin list all", []string{`unexpected argument "all"`}},
		{"plugin show a b", []string{`unexpected argument "b"`}},
		{"plugin accept --pending a", []string{`unexpected argument "a"`}},
	} {
		t.Run(c.args, func(t *testing.T) {
			dir := t.TempDir()
			out, code := runGosidian(t, nil, "", strings.Fields(strings.ReplaceAll(c.args, "VAULT", dir))...)
			if code != 2 {
				t.Errorf("exit code %d, want 2", code)
			}
			for _, want := range c.want {
				if !strings.Contains(out, want) {
					t.Errorf("the output misses %q:\n%s", want, out)
				}
			}
			if left, _ := os.ReadDir(dir); len(left) > 0 {
				t.Errorf("a refused command wrote %v", left)
			}
		})
	}
}

// What the documentation, the image, the presets and the scripts write is
// taken as before.
func TestCLI_TakesTheDocumentedForms(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "from", "a.md"), "a")
	writeFile(t, filepath.Join(dir, "v", "p", "x.md"), "x")
	env := []string{"GOSIDIAN_VAULT=" + filepath.Join(dir, "v")}
	for _, c := range []struct {
		args string
		code int
		want string
	}{
		{"version", 0, version},
		{"--version", 0, version},
		{"--help", 0, "gosidian <command> [arguments]"},
		{"help", 0, "gosidian <command> [arguments]"},
		{"token", 2, "Usage: gosidian token"},
		{"token --help", 0, "Usage: gosidian token"},
		{"pipeline token help", 0, "Usage: gosidian pipeline token"},
		{"plugin -h", 0, "Usage: gosidian plugin"},
		{"healthcheck --url http://127.0.0.1:1/healthz --timeout 1s", 1, "healthcheck:"},
		{"import-vault --from DIR/from --to DIR/to", 0, "Imported 1 files"},
		{"token create --name a --vault DIR/v --state-dir DIR/s", 0, "Token created"},
		{"token create --name a --self-improve=true --scopes read,write --project p", 0, "Token created"},
		{"token list", 0, "opt-in"},
		{"token revoke nope --vault DIR/v", 1, "nope"},
		{"user setup --vault DIR/v --username ada --password-stdin", 0, "provisioned"},
		{"user list", 0, "ada"},
		{"pipeline token create --pipeline p/x.md --name svc", 0, "Run token created"},
		{"pipeline token list --pipeline p/x.md", 0, "svc"},
		{"plugin accept --pending", 0, "no plugins"},
		{"plugin bind storage in p --as nc --write --every 1m --vault DIR/v", 0, "no plugins"},
		{"mirror status --dir DIR/m", 0, "no mirror"},
	} {
		out, code := runGosidian(t, env, "a-password-1234\n", strings.Fields(strings.ReplaceAll(c.args, "DIR", dir))...)
		if code != c.code || !strings.Contains(out, c.want) {
			t.Errorf("%s: exit code %d, want %d and %q in:\n%s", c.args, code, c.code, c.want, out)
		}
	}
}

// Without tokens or accounts the commands say what that means: they said
// that authentication was disabled, as if everyone could come in, where
// nobody can.
func TestCLI_NoTokensNoAccounts(t *testing.T) {
	env := []string{"GOSIDIAN_VAULT=" + t.TempDir()}
	for _, c := range []struct {
		args string
		code int
		want string
	}{
		{"token list", 0, "an MCP request needs one"},
		{"token opt-in --all", 0, "(no tokens)"},
		{"user list", 0, "No accounts."},
		{"user status", 0, "nobody can sign in"},
		{"user disable --all", 0, "No accounts."},
		{"user totp-reset --username ada", 1, "no accounts"},
	} {
		out, code := runGosidian(t, env, "", strings.Fields(c.args)...)
		if code != c.code || !strings.Contains(out, c.want) || strings.Contains(strings.ToLower(out), "auth") {
			t.Errorf("%s: exit code %d, want %d and %q in:\n%s", c.args, code, c.code, c.want, out)
		}
	}
}

func TestMeant(t *testing.T) {
	known := []string{"healthcheck", "import-vault", "plugin", "token", "user"}
	for word, want := range map[string]string{
		"tokne": "token", "tokens": "token", "usr": "user", "helthchek": "healthcheck", "import": "import-vault", "plug": "plugin",
		"serve": "", "x": "", "": "", "notes": "",
	} {
		got := meant(word, known)
		if want != "" {
			want = ` (did you mean "` + want + `"?)`
		}
		if got != want {
			t.Errorf("meant(%q) = %q, want %q", word, got, want)
		}
	}
}
