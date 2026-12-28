package main

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gosidian/gosidian/internal/audit"
	"github.com/gosidian/gosidian/internal/auth"
	"github.com/gosidian/gosidian/internal/projectops"
	"github.com/gosidian/gosidian/internal/projects"
	"github.com/gosidian/gosidian/internal/secrets"
	"github.com/gosidian/gosidian/internal/trash"
	"github.com/gosidian/gosidian/internal/vault"
)

// secretsVault is a vault with the projects p and q, the secrets file of
// v2.197.0 (mail-api, news-api, llm-key and one of gosidian's own) and the
// environment of its key.
func secretsVault(t *testing.T) (dir string, env []string) {
	t.Helper()
	dir = t.TempDir()
	b, err := os.ReadFile(filepath.Join("..", "..", "internal", "secrets", "testdata", "v2.197.0.json"))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, ".gosidian", secrets.FileName), string(b))
	writeFile(t, filepath.Join(dir, "p", "a.md"), "# A")
	writeFile(t, filepath.Join(dir, "q", "b.md"), "# B")
	return dir, []string{"GOSIDIAN_VAULT=" + dir, secrets.EnvVar + "=" + base64.StdEncoding.EncodeToString([]byte(strings.Repeat("\x01", 32)))}
}

// auditOf are the entries of an action, as "path to".
func auditOf(t *testing.T, dir string, action audit.Action) []string {
	t.Helper()
	l, err := audit.Open(filepath.Join(dir, ".gosidian", "audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	if err := l.Each(func(e audit.Entry) {
		if e.Action == action {
			if e.Source != audit.SourceCLI {
				t.Errorf("an entry of the command line says %+v", e)
			}
			out = append(out, e.Path+" "+e.To)
		}
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSecretCmd_Assign(t *testing.T) {
	dir, env := secretsVault(t)
	env = append(env, "GOSIDIAN_PIPELINES_LLM_URL=http://llm.example.com/v1", "GOSIDIAN_PIPELINES_LLM_KEY_SECRET=llm-key")
	run := func(want int, contains string, args ...string) string {
		t.Helper()
		out, code := runGosidian(t, env, "invented-value\n", append([]string{"secret"}, args...)...)
		if code != want || !strings.Contains(out, contains) {
			t.Errorf("secret %v: exit %d, want %d and %q:\n%s", args, code, want, contains, out)
		}
		if strings.Contains(out, "invented") {
			t.Errorf("secret %v prints a value:\n%s", args, out)
		}
		return out
	}
	line := func(name string) string {
		t.Helper()
		for l := range strings.Lines(run(0, name, "list")) {
			if strings.HasPrefix(l, name+" ") {
				return strings.TrimSpace(l)
			}
		}
		t.Fatalf("%s is not listed", name)
		return ""
	}
	for name, want := range map[string]string{"mail-api": "(no project)", "llm-key": "(the server's configuration)", "chat.run.00112233aabbccdd": "(gosidian itself)"} {
		if l := line(name); !strings.HasSuffix(l, want) {
			t.Errorf("listed as %q, want %q", l, want)
		}
	}
	run(0, "the notes of p, q may use it", "assign", "mail-api", "p", "q")
	run(0, "", "assign", "mail-api", "p") // it has it: no second entry
	run(0, "all the projects", "assign", "news-api", "--all-projects")
	run(1, "assign: no project", "assign", "mail-api", "none")
	run(1, "assign:", "assign", "mail-api", "../p")
	run(1, "no such secret", "assign", "missing", "p")
	run(1, "gosidian's own", "assign", "chat.run.00112233aabbccdd", "p")
	run(1, "usage", "assign", "mail-api")
	run(1, "usage", "assign", "mail-api", "p", "--all-projects")
	run(1, "all the projects", "assign", "news-api", "p")
	if l := line("mail-api"); !strings.HasSuffix(l, "p, q") {
		t.Errorf("listed as %q", l)
	}
	if l := line("news-api"); !strings.HasSuffix(l, "(all projects)") {
		t.Errorf("listed as %q", l)
	}
	run(0, "of p may no longer", "unassign", "mail-api", "p")
	run(0, "nothing to take away", "unassign", "mail-api", "p")
	run(0, "of no project now", "unassign", "news-api")
	run(0, "gosidian secret assign new-one <project>", "set", "new-one")
	if out := run(0, "saved", "set", "mail-api"); strings.Contains(out, "no project") {
		t.Errorf("a new value of an assigned secret: %s", out)
	}
	if l := line("mail-api"); !strings.HasSuffix(l, " q") {
		t.Errorf("a new value changed the projects: %q", l)
	}
	run(1, "gosidian's own", "set", "chat.site")
	run(0, "deleted", "delete", "mail-api")
	if got, want := auditOf(t, dir, audit.ActionSecretAssign), []string{"p mail-api", "q mail-api", "* news-api"}; !slices.Equal(got, want) {
		t.Errorf("assigned, in the audit: %v, want %v", got, want)
	}
	if got, want := auditOf(t, dir, audit.ActionSecretUnassign), []string{"p mail-api", "* news-api", "q mail-api"}; !slices.Equal(got, want) {
		t.Errorf("unassigned, in the audit: %v, want %v", got, want)
	}
}

// The first start after v2.197.0 names, once, the secrets that wait for a
// project; then the secrets follow a project renamed, and not one deleted
// and made again or brought back from the trash, with the pipelines off and
// no key on the server.
func TestStart_SecretsOfProjects(t *testing.T) {
	dir, env := secretsVault(t)
	c := startServer(t, dir, append(env, "GOSIDIAN_PIPELINES_ENABLED=true", "GOSIDIAN_PIPELINES_LLM_URL=http://llm.example.com/v1", "GOSIDIAN_PIPELINES_LLM_KEY_SECRET=llm-key")...)
	const waiting = "secrets: 2 belong to no project, and no pipeline or bot may use them: mail-api, news-api ("
	eventually(t, "the secrets that wait", func() bool { return strings.Contains(c.log(), waiting) })
	if strings.Count(c.log(), "belong to no project") != 1 || strings.Contains(c.log(), "invented") {
		t.Errorf("the log:\n%s", c.log())
	}
	c.stop(t)
	c.ended(t)

	usedBy := func(name string) string {
		t.Helper()
		out, _ := runGosidian(t, env, "", "secret", "list")
		for l := range strings.Lines(out) {
			if f := strings.Fields(l); len(f) > 4 && f[0] == name {
				return strings.Join(f[4:], " ")
			}
		}
		return ""
	}
	assign := func(project string) {
		t.Helper()
		if out, code := runGosidian(t, env, "", "secret", "assign", "mail-api", project); code != 0 {
			t.Fatal(out)
		}
	}
	assign("p")
	tokens, err := auth.Open(filepath.Join(dir, ".gosidian", "tokens.json"))
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := tokens.Create("test", nil, []string{auth.ScopeRead, auth.ScopeWrite}, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	c = startServer(t, dir)
	client := &mcpClient{url: c.url, token: token}
	client.call("initialize", `{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}`)
	tool := func(name, args string) string {
		t.Helper()
		out := client.call("tools/call", fmt.Sprintf(`{"name":%q,"arguments":%s}`, name, args))
		if out == "" || strings.Contains(out, `"isError":true`) {
			t.Fatalf("%s: %s", name, out)
		}
		return out
	}
	tool("memory_rename_project", `{"from":"p","to":"renamed"}`)
	if got := usedBy("mail-api"); got != "renamed" {
		t.Errorf("after a rename: %q", got)
	}
	tool("memory_delete_project", `{"name":"renamed"}`)
	if got := usedBy("mail-api"); got != "(no project)" {
		t.Errorf("after a delete: %q", got)
	}
	if !strings.Contains(c.log(), "secrets: renamed, deleted, no longer has mail-api") {
		t.Errorf("the log:\n%s", c.log())
	}
	tool("memory_create_project", `{"name":"renamed"}`)
	if got := usedBy("mail-api"); got != "(no project)" {
		t.Errorf("another project of the name: %q", got)
	}
	assign("renamed")
	if got := usedBy("mail-api"); got != "renamed" {
		t.Errorf("given to the new project: %q", got)
	}
}

// A project back from the trash has the name and the access it had, not its
// secrets: who restores it need not be who gave them.
func TestSecrets_AProjectBackFromTheTrash(t *testing.T) {
	dir, _ := secretsVault(t)
	path := filepath.Join(dir, ".gosidian", secrets.FileName)
	ps, err := projects.Open(filepath.Join(dir, ".gosidian", "projects.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := ps.Set("p", projects.Flags{Since: 1}); err != nil {
		t.Fatal(err)
	}
	store, err := secrets.Open(path, bytes.Repeat([]byte{1}, 32))
	if err != nil {
		t.Fatal(err)
	}
	store.SetSince(projectSince(ps))
	if _, err := store.Assign("mail-api", "test", "p"); err != nil {
		t.Fatal(err)
	}
	projectops.SetDeleteHook(func(name string) {
		if _, err := secrets.ProjectRemoved(path, name); err != nil {
			t.Error(err)
		}
	})
	t.Cleanup(func() { projectops.SetDeleteHook(nil) })
	v, bin := vault.New(dir), trash.New(dir, 0)
	res, err := projectops.Delete(v, nil, ps, nil, bin, "p")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := projectops.RestoreProject(v, nil, ps, nil, bin, res.TrashID, ""); err != nil {
		t.Fatal(err)
	}
	if since := ps.Get("p").Since; since != 1 {
		t.Fatalf("restored as a project named at %d", since)
	}
	if err := store.CheckFor("p", "mail-api"); !errors.Is(err, secrets.ErrRefused) {
		t.Errorf("the project got its secret back: %v", err)
	}
}
