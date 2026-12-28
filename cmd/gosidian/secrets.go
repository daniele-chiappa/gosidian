package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/gosidian/gosidian/internal/audit"
	"github.com/gosidian/gosidian/internal/config"
	"github.com/gosidian/gosidian/internal/projectops"
	"github.com/gosidian/gosidian/internal/projects"
	"github.com/gosidian/gosidian/internal/secrets"
	"github.com/gosidian/gosidian/internal/vault"
)

// Whose the secrets are: a note uses only the ones of its project, which the
// owner assigns with gosidian secret assign.

// allProjects stands for every project in the audit.
const allProjects = "*"

// projectSince is when each project of ps took its name, as the secrets ask
// it: one given to an earlier project of the name is not the later one's.
func projectSince(ps *projects.Store) func(string) time.Time {
	return func(project string) time.Time {
		if ns := ps.Get(project).Since; ns != 0 {
			return time.Unix(0, ns)
		}
		return time.Time{}
	}
}

// configSecrets are the secrets the server's configuration names: they need
// no project.
func configSecrets(pc config.PipelinesConfig) map[string]bool {
	out := map[string]bool{}
	for _, p := range pc.LLM {
		out[p.APIKeySecret] = true
	}
	for _, p := range pc.Plugins {
		out[p.TokenSecret] = true
	}
	return out
}

// logUnassigned says once, at the start, which secrets no note may use: all
// the ones saved before v2.198.0, until the owner says whose they are.
func logUnassigned(sec *secrets.Store, pc config.PipelinesConfig) {
	list, err := sec.List()
	if err != nil {
		log.Printf("secrets: %v", err)
		return
	}
	inConfig := configSecrets(pc)
	var names []string
	for _, e := range list {
		if e.Unassigned() && !inConfig[e.Name] {
			names = append(names, e.Name)
		}
	}
	if len(names) > 0 {
		log.Printf("secrets: %d belong to no project, and no pipeline or bot may use them: %s (gosidian secret assign <name> <project>, or --all-projects)",
			len(names), strings.Join(names, ", "))
	}
}

// secretProjects are the commands that say whose the secrets are.
type secretProjects struct {
	store *secrets.Store
	sdir  string
	vault string
}

func (c secretProjects) assign(name string, names []string, all bool) {
	if all {
		changed, err := c.store.AssignAll(name, "cli")
		if err != nil {
			log.Fatalf("assign: %v", err)
		}
		if changed {
			c.audit(audit.ActionSecretAssign, name, allProjects)
		}
		fmt.Printf("Secret %s is of all the projects: the notes of any may use it, of those to come too.\n", name)
		return
	}
	v := vault.New(c.vault)
	for i, p := range names {
		clean, err := v.CheckExistingProject(p)
		if err != nil {
			log.Fatalf("assign: %v", err)
		}
		if !projectops.FolderExists(v, clean) {
			log.Fatalf("assign: no project %q in the vault", clean)
		}
		names[i] = clean
	}
	added, err := c.store.Assign(name, "cli", names...)
	if err != nil {
		log.Fatalf("assign: %v", err)
	}
	c.audit(audit.ActionSecretAssign, name, added...)
	fmt.Printf("Secret %s: the notes of %s may use it.\n", name, strings.Join(names, ", "))
}

func (c secretProjects) unassign(name string, names []string) {
	removed, err := c.take(name, names...)
	if err != nil {
		log.Fatalf("unassign: %v", err)
	}
	switch {
	case slices.Equal(removed, []string{allProjects}):
		fmt.Printf("Secret %s is of no project now.\n", name)
	case len(removed) == 0:
		fmt.Printf("Secret %s: nothing to take away.\n", name)
	default:
		fmt.Printf("Secret %s: the notes of %s may no longer use it.\n", name, strings.Join(removed, ", "))
	}
}

// take takes a secret from projects, or from all it has, writes it in the
// audit and returns from which.
func (c secretProjects) take(name string, names ...string) (removed []string, err error) {
	removed, all, err := c.store.Unassign(name, names...)
	if err != nil {
		return nil, err
	}
	if all {
		removed = []string{allProjects}
	}
	c.audit(audit.ActionSecretUnassign, name, removed...)
	return removed, nil
}

// delete deletes a secret, taken first from the projects it has.
func (c secretProjects) delete(name string) {
	_, err := c.take(name)
	if err == nil {
		err = c.store.Delete(name)
	}
	if err != nil {
		log.Fatalf("delete: %v", err)
	}
	fmt.Printf("Secret %s deleted.\n", name)
}

// audit writes an entry for each project a secret was given to or taken from.
func (c secretProjects) audit(action audit.Action, name string, names ...string) {
	l, err := audit.Open(filepath.Join(c.sdir, "audit.jsonl"))
	for _, p := range names {
		if err == nil {
			err = l.Write(audit.Entry{Source: audit.SourceCLI, Actor: "cli", Action: action, Path: p, To: name})
		}
	}
	if err != nil {
		log.Printf("the audit log: %v", err)
	}
}

func (c secretProjects) list() {
	list, err := c.store.List()
	if err != nil {
		log.Fatalf("list: %v", err)
	}
	if len(list) == 0 {
		fmt.Println("(no secrets)")
		return
	}
	cfg, err := config.Load(filepath.Join(c.sdir, "config.toml"))
	if err == nil {
		err = cfg.ApplyEnv()
	}
	inConfig := map[string]bool{}
	if err != nil {
		log.Printf("config: %v: the secrets it names are not told apart", err)
	} else {
		inConfig = configSecrets(cfg.Pipelines)
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tUPDATED\tUSED BY")
	for _, e := range list {
		fmt.Fprintf(w, "%s\t%s\t%s\n", e.Name, cliTime(e.Updated), usedBy(e, inConfig[e.Name]))
	}
	_ = w.Flush()
	if slices.ContainsFunc(list, func(e secrets.Entry) bool { return e.Unassigned() && !inConfig[e.Name] }) {
		fmt.Println("\nA secret of no project is used by no pipeline and no bot: gosidian secret assign <name> <project>")
	}
}

func usedBy(e secrets.Entry, inConfig bool) string {
	by := slices.Clone(e.Projects)
	if e.All {
		by = append(by, "(all projects)")
	}
	if inConfig {
		by = append(by, "(the server's configuration)")
	}
	switch {
	case e.Reserved:
		return "(gosidian itself)"
	case len(by) == 0:
		return "(no project)"
	}
	return strings.Join(by, ", ")
}
