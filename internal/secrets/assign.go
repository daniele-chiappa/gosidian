package secrets

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"
)

// reservedPrefix begins the names of the secrets gosidian keeps for itself:
// the run tokens of the chat bots and the keys their users' tokens are
// signed with (internal/chatbot).
const reservedPrefix = "chat."

// Reserved says whether name is one gosidian keeps for its own secrets: no
// note may use it, whatever its project.
func Reserved(name string) bool { return strings.HasPrefix(name, reservedPrefix) }

// ErrRefused is the error, for errors.Is, of a secret a note may not use.
var ErrRefused = errors.New("the note may not use this secret")

// refusal is an ErrRefused that says what to do about it.
type refusal string

func (r refusal) Error() string        { return string(r) }
func (r refusal) Is(target error) bool { return target == ErrRefused }

// grant is who gave a secret to a project (or to all), and when.
type grant struct {
	At time.Time `json:"at"`
	By string    `json:"by,omitempty"`
}

// SetSince tells the store when each project took its name, the zero time
// when not known: a secret given to an earlier project of the name is not
// the later one's. Call it before the store is used.
func (s *Store) SetSince(since func(project string) time.Time) { s.since = since }

// stands says whether g was given to the project that has the name now.
func (s *Store) stands(project string, g grant) bool {
	return s.since == nil || !g.At.Before(s.since(project))
}

// GetFor returns the value of a secret a note of project names. started is
// when what asks began, a pipeline's run, or the zero time: a run of an
// earlier project of the name gets none of this one's. The error of a
// secret the note may not use is an ErrRefused.
func (s *Store) GetFor(project, name string, started time.Time) (string, error) {
	mu.Lock()
	defer mu.Unlock()
	v, err := s.lookup(project, name, started)
	if err != nil {
		return "", err
	}
	return s.open(name, v)
}

// CheckFor is the error GetFor would give a note of project now, for the
// checks of a note before it runs.
func (s *Store) CheckFor(project, name string) error {
	mu.Lock()
	defer mu.Unlock()
	_, err := s.lookup(project, name, time.Time{})
	return err
}

func (s *Store) lookup(project, name string, started time.Time) (sealed, error) {
	switch {
	case !nameRe.MatchString(name):
		return sealed{}, refusal(fmt.Sprintf("%q is not the name of a secret (lowercase letters, digits, _ . -, starting with a letter)", name))
	case Reserved(name):
		return sealed{}, refusal(fmt.Sprintf("secret %q: the names %s* are gosidian's own, no note may use them; save the value under another name", name, reservedPrefix))
	}
	f, err := load(s.path)
	if err != nil {
		return sealed{}, err
	}
	v, ok := f.Secrets[name]
	if ok && v.All != nil {
		return v, nil
	}
	if ok && s.usable(project, v, started) {
		return v, nil
	}
	// One answer whether the secret is missing, nobody's or another
	// project's: who writes notes in one learns nothing of the others'.
	return sealed{}, refusal(fmt.Sprintf("the project %q has no secret %q: the owner of the server assigns it with `gosidian secret assign %s %s` (after `gosidian secret set %s`, when it is not saved yet)",
		project, name, name, shellArg(project), name))
}

func (s *Store) usable(project string, v sealed, started time.Time) bool {
	g, ok := v.Projects[project]
	if !ok || !s.stands(project, g) {
		return false
	}
	return s.since == nil || started.IsZero() || !started.Before(s.since(project))
}

var plainArg = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)

// shellArg is a project's name as an argument of a command to copy: who
// names a project must not write what the owner runs.
func shellArg(name string) string {
	if plainArg.MatchString(name) {
		return name
	}
	q := "'" + strings.ReplaceAll(name, "'", `'\''`) + "'"
	if strings.HasPrefix(name, "-") {
		return "-- " + q
	}
	return q
}

// Assign gives a secret to projects, beside the ones it has, and returns
// those that did not have it. by is who does it.
func (s *Store) Assign(name, by string, projects ...string) (added []string, err error) {
	err = update(s.path, func(f *file) (bool, error) {
		v, err := assignable(f, name)
		if err != nil {
			return false, err
		}
		if v.All != nil {
			return false, fmt.Errorf("secret %q is already of all the projects: unassign it first, to give it to some", name)
		}
		if v.Projects == nil {
			v.Projects = map[string]grant{}
		}
		for _, p := range projects {
			if g, ok := v.Projects[p]; ok && s.stands(p, g) {
				continue
			}
			v.Projects[p] = grant{At: time.Now().UTC(), By: by}
			added = append(added, p)
		}
		f.Secrets[name] = v
		return len(added) > 0, nil
	})
	if err != nil {
		return nil, err
	}
	return added, nil
}

// AssignAll gives a secret to every project, those to come too, in place of
// the ones it has; changed is false when it was so already.
func (s *Store) AssignAll(name, by string) (changed bool, err error) {
	err = update(s.path, func(f *file) (bool, error) {
		v, err := assignable(f, name)
		if err != nil {
			return false, err
		}
		changed = v.All == nil
		if changed {
			v.All, v.Projects = &grant{At: time.Now().UTC(), By: by}, nil
			f.Secrets[name] = v
		}
		return changed, nil
	})
	return changed && err == nil, err
}

// Unassign takes a secret from projects, or from all it has when none is
// named, and returns the ones it had; all says it was of every project.
func (s *Store) Unassign(name string, projects ...string) (removed []string, all bool, err error) {
	err = update(s.path, func(f *file) (bool, error) {
		v, ok := f.Secrets[name]
		if !ok {
			return false, fmt.Errorf("%w: %q", ErrNotFound, name)
		}
		if v.All != nil && len(projects) > 0 {
			return false, fmt.Errorf("secret %q is of all the projects: unassign it without naming one, then give it to the ones that need it", name)
		}
		if len(projects) == 0 {
			for p := range v.Projects {
				projects = append(projects, p)
			}
			sort.Strings(projects)
		}
		for _, p := range projects {
			if _, ok := v.Projects[p]; ok {
				delete(v.Projects, p)
				removed = append(removed, p)
			}
		}
		all, v.All = v.All != nil, nil
		f.Secrets[name] = v
		return all || len(removed) > 0, nil
	})
	if err != nil {
		return nil, false, err
	}
	return removed, all, nil
}

func assignable(f *file, name string) (sealed, error) {
	if Reserved(name) {
		return sealed{}, fmt.Errorf("secret %q: the names %s* are gosidian's own and go to no project", name, reservedPrefix)
	}
	v, ok := f.Secrets[name]
	if !ok {
		return sealed{}, fmt.Errorf("%w: %q (gosidian secret set %s)", ErrNotFound, name, name)
	}
	return v, nil
}

// ProjectRenamed moves the secrets of project from to its new name, to.
// since is when from had taken its name, the zero time when not known: what
// an earlier project of that name had does not move. It needs no key, as a
// server without one renames projects too.
func ProjectRenamed(path, from, to string, since time.Time) error {
	_, err := updateProjects(path, func(v sealed) bool {
		_, had := v.Projects[to]
		delete(v.Projects, to)
		g, ok := v.Projects[from]
		if ok {
			delete(v.Projects, from)
			if !g.At.Before(since) {
				// Given to the project under its new name as of now, or it
				// would be older than the name.
				g.At = time.Now().UTC()
				v.Projects[to] = g
			}
		}
		return had || ok
	})
	return err
}

// ProjectRemoved takes from a deleted project the secrets it had: one made
// later with the name, or the same one back from the trash, does not get
// them back. It returns their names, and needs no key.
func ProjectRemoved(path, project string) (names []string, err error) {
	return updateProjects(path, func(v sealed) bool {
		_, ok := v.Projects[project]
		delete(v.Projects, project)
		return ok
	})
}

// updateProjects changes the projects of each secret of the file, when
// there is one, and returns the names of those that changed.
func updateProjects(path string, change func(sealed) bool) (names []string, err error) {
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	err = update(path, func(f *file) (bool, error) {
		for name, v := range f.Secrets {
			if change(v) {
				names = append(names, name)
			}
		}
		return len(names) > 0, nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(names)
	return names, nil
}
