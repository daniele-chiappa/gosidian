package discussion

import (
	"errors"
	"slices"
	"strings"
	"time"
)

// The levels of who speaks, as Matrix's power levels: what a message may
// do depends on its author's.
const (
	// LevelObserver reads only.
	LevelObserver = 0
	// LevelMember writes: the participant roles, the people of the project.
	LevelMember = 50
	// LevelChair gives the floor, wakes every role, pauses and closes.
	LevelChair = 75
	// LevelOwner does all: the moderators, the team's approvers and the
	// owners.
	LevelOwner = 100
)

// Roster is who takes part in a discussion, with their levels: its roles
// (participants, observers, the chair), and the team's approvers, people
// at LevelOwner. The other people of the project speak at LevelMember.
type Roster struct {
	Chair     string         `json:"chair"`
	Roles     map[string]int `json:"roles"`
	Approvers []string       `json:"approvers,omitempty"`
	Resident  []string       `json:"resident,omitempty"`
	// Moderators are accounts at level 100 the discussion names.
	Moderators []string `json:"moderators,omitempty"`
	// People are the accounts that wrote in the discussion lately, whom a
	// message may mention too.
	People []string `json:"-"`
	// Members are the accounts that read the discussion's project: a
	// message may mention them too, and the people mentioned are told.
	Members   []string `json:"-"`
	delegates []delegation
}

type delegation struct {
	role string
	to   []string
}

// Author is who writes a message: a role of the team, or a person (an
// account of gosidian), with the level the roster gives, and By the token
// that wrote it for a role (its name and id, set by the server).
type Author struct {
	Name   string `json:"name"`
	Person bool   `json:"person,omitempty"`
	Level  int    `json:"level"`
	By     string `json:"by,omitempty"`
}

// Role is the author speaking as the role name, by the token by: ok is
// false when the role takes no part.
func (r Roster) Role(name, by string) (Author, bool) {
	level, ok := r.Roles[name]
	return Author{Name: name, Level: level, By: by}, ok
}

// Person is the author speaking as the account name; owner says it is an
// owner of the installation.
func (r Roster) Person(name string, owner bool) Author {
	level := LevelMember
	if owner || slices.Contains(r.Approvers, name) || slices.Contains(r.Moderators, name) {
		level = LevelOwner
	}
	return Author{Name: name, Person: true, Level: level}
}

// Errors of a message or a change of state the roster refuses.
var (
	ErrClosed   = errors.New("the discussion is closed: nobody writes in it")
	ErrPaused   = errors.New("the discussion is paused: only people write until it opens again")
	ErrObserver = errors.New("an observer reads the discussion and does not write in it")
	ErrNoStatus = errors.New("only the chair and the people at level 100 (its moderators, the team's approvers, the owners) pause, open and close the discussion")
)

// MayPost says whether author may write in a discussion in status.
func MayPost(status string, author Author) error {
	switch {
	case status == StatusClosed:
		return ErrClosed
	case author.Level < LevelMember:
		return ErrObserver
	case status == StatusPaused && !author.Person:
		return ErrPaused
	}
	return nil
}

// MaySetStatus says whether author may pause, open or close a discussion.
func MaySetStatus(author Author) error {
	if author.Level < LevelChair {
		return ErrNoStatus
	}
	return nil
}

// Mentionable says whether a @name in a message names someone who takes
// part: a role that writes, one of the team's approvers, a moderator, a
// person who wrote in the discussion, or an account that reads its project.
func (r Roster) Mentionable(name string) bool {
	if level, ok := r.Roles[name]; ok {
		return level >= LevelMember
	}
	return slices.Contains(r.Approvers, name) || slices.Contains(r.Moderators, name) || slices.Contains(r.People, name) ||
		slices.Contains(r.Members, name)
}

// Told are the people a message of author mentions, whom it tells: the
// names of m.To that are no role of the discussion, but author.
func (r Roster) Told(author Author, m Message) []string {
	var out []string
	for _, n := range m.To {
		if _, role := r.Roles[n]; role || n == author.Name {
			continue
		}
		out = append(out, n)
	}
	return out
}

// MayWake says whether a message of author mentioning the role target
// wakes it (phase 2): the people and the chair wake every role that
// writes; a role wakes the chair and the roles it delegates to. Nobody
// wakes itself.
func (r Roster) MayWake(author Author, target string) bool {
	level, ok := r.Roles[target]
	if !ok || level < LevelMember || (!author.Person && author.Name == target) {
		return false
	}
	if author.Person || author.Level >= LevelChair || target == r.Chair {
		return true
	}
	for _, d := range r.delegates {
		if d.role == author.Name {
			return slices.Contains(d.to, target)
		}
	}
	return false
}

// ValidStatus says whether s is a status a discussion may be put in.
func ValidStatus(s string) bool {
	return s == StatusOpen || s == StatusPaused || s == StatusClosed
}

// Page is a discussion as read: its team, topic, status and roster, the
// messages after a cursor, the cursor to read on from (Next), and whether
// more messages wait past the limit (More). You is the reader's own author
// when the web UI asks, for the buttons it may show.
type Page struct {
	Path      string         `json:"path"`
	Team      string         `json:"team"`
	Folder    string         `json:"folder"`
	Topic     string         `json:"topic,omitempty"`
	Status    string         `json:"status"`
	Chair     string         `json:"chair"`
	Roles     map[string]int `json:"roles"`
	Approvers []string       `json:"approvers,omitempty"`
	// Moderators and People: the accounts at level 100 the discussion
	// names, and those that wrote in it lately. Members: the accounts that
	// read its project, whom a message may mention (the web UI's page).
	Moderators []string `json:"moderators,omitempty"`
	People     []string `json:"people,omitempty"`
	Members    []string `json:"members,omitempty"`
	Wake       string   `json:"wake"`
	Resident   []string `json:"resident,omitempty"`
	// Listening is when each resident role last waited on the discussion.
	Listening map[string]time.Time `json:"listening,omitempty"`
	Messages  []Message            `json:"messages"`
	Next      string               `json:"next,omitempty"`
	More      bool                 `json:"more,omitempty"`
	You       *Author              `json:"you,omitempty"`
}

// Error is a refusal of a discussion's read or write: Msg says why, Status
// is the HTTP status that fits it.
type Error struct {
	Status int
	Msg    string
}

func (e *Error) Error() string { return e.Msg }

// Wakes are the roles a message of author wakes, by the discussion's wake
// (phase 2): with mention, the roles it mentions that author may wake; with
// chair, the chair for a message of another, and for the chair's own the
// roles it mentions; with none, no role. The resident roles listen
// themselves and are left out.
func (r Roster) Wakes(wake string, author Author, m Message) []string {
	var out []string
	add := func(role string) {
		if !slices.Contains(r.Resident, role) && !slices.Contains(out, role) && r.MayWake(author, role) {
			out = append(out, role)
		}
	}
	switch wake {
	case WakeMention:
		for _, n := range m.To {
			add(n)
		}
	case WakeChair:
		if author.Person || author.Name != r.Chair {
			add(r.Chair)
			break
		}
		for _, n := range m.To {
			add(n)
		}
	}
	return out
}

// Streak is how many messages of agents close msgs, with no person's
// among them, nor the server's (a pause at a limit starts it again): the
// turns the agents took in a row.
func Streak(msgs []Message) int {
	n := 0
	for i := len(msgs) - 1; i >= 0 && !msgs[i].Person && !msgs[i].System; i-- {
		n++
	}
	return n
}

// Count is how many of msgs role wrote.
func Count(msgs []Message, role string) int {
	n := 0
	for _, m := range msgs {
		if !m.Person && !m.System && m.Author == role {
			n++
		}
	}
	return n
}

// Since are the messages a role's agent has not seen: those after its last
// message in msgs, or all of them when it wrote none. A run writes its
// answer when its agent ends, and what others wrote meanwhile comes before
// it: then they are those after the message it answered, but for its own.
func Since(msgs []Message, role string) []Message {
	own := func(m Message) bool { return !m.Person && !m.System && m.Author == role }
	for i := len(msgs) - 1; i >= 0; i-- {
		if !own(msgs[i]) {
			continue
		}
		if m := msgs[i]; m.Re != "" && strings.HasPrefix(m.By, "run:") {
			if j := slices.IndexFunc(msgs[:i], func(x Message) bool { return x.ID == m.Re }); j >= 0 {
				return slices.DeleteFunc(slices.Clone(msgs[j+1:]), own)
			}
		}
		return msgs[i+1:]
	}
	return msgs
}
