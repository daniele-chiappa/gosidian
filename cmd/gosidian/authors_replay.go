package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/gosidian/gosidian/internal/audit"
	"github.com/gosidian/gosidian/internal/index"
)

// authorsRules is the version of what a replay makes of the audit log:
// bump it whenever authorEvents, index.AuthorTable.Apply or
// authorsReplay.of would give another table for the same lines, or the next
// start goes on from one made by the old code. TestAuthorsReplay_Golden
// fails when the table of its log changes without a bump.
const authorsRules = 1

// authorsReplay is the authors of the notes as a part of the audit log
// gives them, from its beginning. The index keeps one from a start to the
// next, which then reads only the lines after it. It depends on those bytes
// and on the code alone: who wrote stays as the log says it, and the names
// shown are looked up at each start, so a token or an account renamed or
// gone since asks for no other replay.
type authorsReplay struct {
	Rules string            `json:"rules"`
	Read  audit.Mark        `json:"read"`
	Notes index.AuthorTable `json:"notes"`
	moved bool              // Read is not where the replay kept is
}

// replayRules says which code made a replay: a release goes on only from its
// own, a build without a number of its own from those of the same rules.
func replayRules() string { return fmt.Sprintf("%d %s", authorsRules, version) }

func newAuthorsReplay() *authorsReplay {
	return &authorsReplay{Rules: replayRules(), Notes: index.AuthorTable{}}
}

// keptReplay is the replay idx keeps, a new one when it has none this build
// can go on from.
func keptReplay(idx *index.Index) (*authorsReplay, error) {
	s, err := idx.AuthorsReplay()
	if err != nil || s == "" {
		return newAuthorsReplay(), err
	}
	var r authorsReplay
	if err := json.Unmarshal([]byte(s), &r); err != nil || r.Rules != replayRules() || r.Notes == nil {
		return newAuthorsReplay(), err
	}
	return &r, nil
}

// keep stores r in idx, for the next start.
func (r *authorsReplay) keep(idx *index.Index) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return idx.KeepAuthorsReplay(string(data))
}

// read replays the entries of al after the part r holds, and tells how many
// writes they were. ok is false when al no longer begins with that part: r
// is then as it was, and only a new replay can read al.
func (r *authorsReplay) read(al *audit.Log) (writes int, ok bool, err error) {
	next, ok, err := al.EachAfter(r.Read, func(e audit.Entry) {
		for _, ev := range authorEvents(e, r) {
			r.Notes.Apply(ev)
			writes++
		}
	})
	// The zero Mark: r holds a line that is not whole yet, or the read
	// failed; the next start goes on from the replay kept before.
	if next != (audit.Mark{}) && next != r.Read {
		r.Read, r.moved = next, true
	}
	return writes, ok, err
}

// of is who wrote e as the log says it: all that authorNames.of reads of an
// entry. The connection after an MCP actor's "@" is not in the name.
func (r *authorsReplay) of(e audit.Entry) string {
	actor := e.Actor
	if e.Source != audit.SourceHTTP {
		actor, _, _ = strings.Cut(actor, "@")
	}
	by, _ := json.Marshal([4]string{string(e.Source), e.Token, e.UserID, actor}) // strings always marshal
	return string(by)
}

// named is the table of r with each writer as names shows it. It takes r's
// own: r is of no use after it.
func (r *authorsReplay) named(names *authorNames) index.AuthorTable {
	shown := map[string]string{"": ""} // no creator known
	name := func(by string) string {
		s, ok := shown[by]
		if !ok {
			var f [4]string
			if json.Unmarshal([]byte(by), &f) == nil {
				s = names.of(audit.Entry{Source: audit.Source(f[0]), Token: f[1], UserID: f[2], Actor: f[3]})
			}
			shown[by] = s
		}
		return s
	}
	for _, a := range r.Notes {
		a.CreatedBy, a.ModifiedBy = name(a.CreatedBy), name(a.ModifiedBy)
	}
	return r.Notes
}
