// Package discussion reads the notes `type: discussion` (IMP-265): a
// conversation between the agents of a team and the people of its project,
// whose ```discussion block of YAML names the team, the topic, who takes
// part and how. The server writes its messages, one note per day in a
// folder; their authors speak with the levels the team gives them.
package discussion

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/gosidian/gosidian/internal/fleet"
	"github.com/gosidian/gosidian/internal/parser"
)

// Lang is the fence of the block; NoteType the type of a discussion's
// note, DayType that of the notes holding its messages, one per day.
const (
	Lang     = "discussion"
	NoteType = "discussion"
	DayType  = "discussion-day"
)

// The ways a discussion wakes the agents of its roles (phase 2).
const (
	WakeMention = "mention"
	WakeChair   = "chair"
	WakeNone    = "none"
)

// The states of a discussion, in its note's frontmatter (status).
const (
	StatusOpen   = "open"
	StatusPaused = "paused"
	StatusClosed = "closed"
)

// Spec is a discussion as its note declares it.
type Spec struct {
	// Path is the discussion's note.
	Path string `json:"path"`
	// Team is the vault path of the team's note; "" for a discussion of
	// people alone.
	Team  string `json:"team,omitempty"`
	Topic string `json:"topic,omitempty"`
	// Participants are the roles of the team that speak; empty, all of
	// them. Observers are roles that read only.
	Participants []string `json:"participants,omitempty"`
	Observers    []string `json:"observers,omitempty"`
	// Resident are roles whose agents listen themselves (a session that
	// waits on the discussion, on a server of its own): no pipeline is
	// started for them.
	Resident []string `json:"resident,omitempty"`
	// Chair gives the floor; empty, the team's coordinator.
	Chair string `json:"chair,omitempty"`
	// Moderators are accounts that speak at level 100: who created the
	// discussion, and whom it names.
	Moderators []string `json:"moderators,omitempty"`
	Wake       string   `json:"wake"`
	Limits     Limits   `json:"limits"`
	Messages   Messages `json:"messages"`
}

// Limits bound the agents of a discussion (phase 2): agents' messages in a
// row without a person's, an agent's messages in a day, the wait between
// two wakes of one role, and what the discussion's runs may spend in a day
// (0: only the team's budget).
type Limits struct {
	MaxTurns int           `json:"max_turns"`
	PerAgent int           `json:"per_agent"`
	Cooldown time.Duration `json:"cooldown"`
	DayUSD   float64       `json:"day_usd,omitempty"`
}

// Messages says where the messages go, a note per day, and how long those
// notes are kept (0: always).
type Messages struct {
	Folder string        `json:"folder"`
	Keep   time.Duration `json:"keep,omitempty"`
}

// The limits of a block that sets none.
const (
	DefaultMaxTurns = 20
	DefaultPerAgent = 10
	DefaultCooldown = 30 * time.Second
)

// Problem is what keeps a block from reading as a discussion; Line counts
// from the note's first line when FromNote gives it.
type Problem struct {
	Line int    `json:"line,omitempty"`
	Msg  string `json:"message"`
}

func (p Problem) String() string {
	if p.Line > 0 {
		return "line " + strconv.Itoa(p.Line) + ": " + p.Msg
	}
	return p.Msg
}

// Block is a ```discussion block of a note, at its line.
type Block struct {
	Line int
	Src  string
}

// Find returns the discussion blocks of a note's body.
func Find(body []byte) []Block {
	fenced := parser.FindFenced(body, Lang)
	out := make([]Block, 0, len(fenced))
	for _, b := range fenced {
		out = append(out, Block{Line: strings.Count(string(body[:b.Start]), "\n") + 1, Src: b.Spec})
	}
	return out
}

var (
	roleName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,47}$`)
	// accountName is how a block names an account of gosidian.
	accountName = regexp.MustCompile(`^[^\s,\[\]{}#@:"'/\\]{1,64}$`)
	lineRe      = regexp.MustCompile(`line (\d+)`)
	fieldRe     = regexp.MustCompile(`line (\d+): field (\S+) not found in type \S+`)
)

const maxTopic = 2000

type rawSpec struct {
	Team         string   `yaml:"team"`
	Topic        string   `yaml:"topic"`
	Participants []string `yaml:"participants"`
	Observers    []string `yaml:"observers"`
	Resident     []string `yaml:"resident"`
	Chair        string   `yaml:"chair"`
	Moderators   []string `yaml:"moderators"`
	Wake         string   `yaml:"wake"`
	Limits       struct {
		MaxTurns *int     `yaml:"max_turns"`
		PerAgent *int     `yaml:"per_agent"`
		Cooldown string   `yaml:"cooldown"`
		DayUSD   *float64 `yaml:"day_usd"`
	} `yaml:"limits"`
	Messages struct {
		Folder string `yaml:"folder"`
		Keep   string `yaml:"keep"`
	} `yaml:"messages"`
}

// Parse reads a block of the note at notePath, without its team: Check
// holds it against the team. A block that does not read still gives what
// it could, with its problems.
func Parse(src, notePath string) (Spec, []Problem) {
	project, _, _ := strings.Cut(notePath, "/")
	s := Spec{Path: notePath, Wake: WakeMention,
		Limits:   Limits{MaxTurns: DefaultMaxTurns, PerAgent: DefaultPerAgent, Cooldown: DefaultCooldown},
		Messages: Messages{Folder: strings.TrimSuffix(notePath, path.Ext(notePath))}}
	var r rawSpec
	dec := yaml.NewDecoder(strings.NewReader(src))
	dec.KnownFields(true)
	if err := dec.Decode(&r); err != nil && err.Error() != "EOF" {
		msg := err.Error()
		if m := fieldRe.FindStringSubmatch(msg); m != nil {
			line, _ := strconv.Atoi(m[1])
			return s, []Problem{{Line: line, Msg: fmt.Sprintf("%s is no field of a discussion: team, topic, participants, observers, resident, chair, moderators, wake, limits, messages", m[2])}}
		}
		p := Problem{Msg: "the YAML does not read: " + strings.TrimPrefix(msg, "yaml: ")}
		if m := lineRe.FindStringSubmatch(msg); m != nil {
			p.Line, _ = strconv.Atoi(m[1])
		}
		return s, []Problem{p}
	}
	var problems []Problem
	bad := func(format string, args ...any) {
		problems = append(problems, Problem{Msg: fmt.Sprintf(format, args...)})
	}
	s.Team = fleet.LinkPath(r.Team, project)
	if s.Team != "" && !strings.HasPrefix(s.Team, project+"/") {
		bad("team: %s is not in the project %s; a discussion takes a team of its own project", s.Team, project)
	}
	s.Topic = strings.TrimSpace(r.Topic)
	if len(s.Topic) > maxTopic {
		bad("topic: at most %d characters", maxTopic)
	}
	roles := func(field string, in []string) []string {
		var out []string
		for _, n := range in {
			n = strings.TrimSpace(n)
			switch {
			case !roleName.MatchString(n):
				bad("%s: %q is no role's name", field, n)
			case slices.Contains(out, n):
				bad("%s: %s twice", field, n)
			default:
				out = append(out, n)
			}
		}
		return out
	}
	s.Participants = roles("participants", r.Participants)
	s.Observers = roles("observers", r.Observers)
	s.Resident = roles("resident", r.Resident)
	for _, o := range s.Observers {
		if slices.Contains(s.Participants, o) {
			bad("observers: %s is a participant too", o)
		}
		if slices.Contains(s.Resident, o) {
			bad("resident: %s is an observer, who does not write", o)
		}
	}
	for _, n := range r.Moderators {
		n = strings.TrimSpace(n)
		switch {
		case !accountName.MatchString(n):
			bad("moderators: %q is no account's name", n)
		case slices.Contains(s.Moderators, n):
			bad("moderators: %s twice", n)
		default:
			s.Moderators = append(s.Moderators, n)
		}
	}
	if s.Team == "" {
		// People alone: no roles, nobody to wake.
		for field, set := range map[string]bool{"participants": len(r.Participants) > 0, "observers": len(r.Observers) > 0,
			"resident": len(r.Resident) > 0, "chair": strings.TrimSpace(r.Chair) != ""} {
			if set {
				bad("%s: roles of a team; name the team, or leave it out for a discussion of people", field)
			}
		}
		s.Wake = WakeNone
	}
	if c := strings.TrimSpace(r.Chair); c != "" {
		if !roleName.MatchString(c) {
			bad("chair: %q is no role's name", c)
		}
		s.Chair = c
	}
	if w := strings.TrimSpace(r.Wake); w != "" {
		if w != WakeMention && w != WakeChair && w != WakeNone {
			bad("wake: mention, chair or none")
		}
		s.Wake = w
	}
	if v := r.Limits.MaxTurns; v != nil {
		if *v < 1 {
			bad("limits.max_turns: 1 or more")
		}
		s.Limits.MaxTurns = *v
	}
	if v := r.Limits.PerAgent; v != nil {
		if *v < 1 {
			bad("limits.per_agent: 1 or more")
		}
		s.Limits.PerAgent = *v
	}
	if c := strings.TrimSpace(r.Limits.Cooldown); c != "" {
		d, err := time.ParseDuration(c)
		if err != nil || d < 0 {
			bad("limits.cooldown: a duration, as 30s or 2m")
		}
		s.Limits.Cooldown = d
	}
	if v := r.Limits.DayUSD; v != nil {
		if *v < 0 {
			bad("limits.day_usd: 0 or more")
		}
		s.Limits.DayUSD = *v
	}
	if f := strings.Trim(strings.TrimSpace(r.Messages.Folder), "/"); f != "" {
		if strings.Contains(f, "..") || path.Clean(f) != f || strings.HasPrefix(f, ".") {
			bad("messages.folder %q: a folder of the project", f)
		}
		s.Messages.Folder = project + "/" + f
	}
	if k := strings.TrimSpace(r.Messages.Keep); k != "" {
		d, err := parseKeep(k)
		if err != nil {
			bad("messages.keep: %v", err)
		}
		s.Messages.Keep = d
	}
	return s, problems
}

// FromNote reads the discussion of a note: ok is false when the note has
// no ```discussion block; the problems say why it does not read.
func FromNote(notePath string, body []byte) (Spec, []Problem, bool) {
	blocks := Find(body)
	switch len(blocks) {
	case 0:
		return Spec{}, nil, false
	case 1:
	default:
		return Spec{}, []Problem{{Msg: fmt.Sprintf("the note has %d ```discussion blocks, a discussion has one", len(blocks))}}, true
	}
	s, problems := Parse(blocks[0].Src, notePath)
	for i := range problems {
		if problems[i].Line > 0 {
			problems[i].Line += blocks[0].Line
		}
	}
	return s, problems, true
}

// Check holds the discussion against its team: the chair, the participants
// and the observers are roles of it. With them it gives the roster.
func Check(s Spec, team fleet.Team) (Roster, []Problem) {
	var problems []Problem
	bad := func(format string, args ...any) {
		problems = append(problems, Problem{Msg: fmt.Sprintf(format, args...)})
	}
	if s.Team == "" {
		// A discussion of people: its moderators at level 100, the others
		// at 50.
		return Roster{Roles: map[string]int{}, Moderators: slices.Clone(s.Moderators)}, nil
	}
	r := Roster{Chair: s.Chair, Roles: map[string]int{}, Approvers: slices.Clone(team.Approvers), Moderators: slices.Clone(s.Moderators)}
	if r.Chair == "" {
		r.Chair = team.Coordinator
	}
	has := func(n string) bool { _, ok := team.Role(n); return ok }
	participants := s.Participants
	if len(participants) == 0 {
		for _, role := range team.Roles {
			if !slices.Contains(s.Observers, role.Name) {
				participants = append(participants, role.Name)
			}
		}
	}
	for _, n := range participants {
		if !has(n) {
			bad("participants: %s is no role of %s", n, s.Team)
			continue
		}
		r.Roles[n] = LevelMember
	}
	for _, n := range s.Observers {
		if !has(n) {
			bad("observers: %s is no role of %s", n, s.Team)
			continue
		}
		r.Roles[n] = LevelObserver
	}
	switch {
	case r.Chair == "":
		bad("chair: the team has no coordinator, name the role that gives the floor")
	case !has(r.Chair):
		bad("chair: %s is no role of %s", r.Chair, s.Team)
	case slices.Contains(s.Observers, r.Chair):
		bad("chair: %s is an observer", r.Chair)
	default:
		r.Roles[r.Chair] = LevelChair
	}
	for _, n := range s.Resident {
		if r.Roles[n] < LevelMember {
			bad("resident: %s is no role that writes in the discussion", n)
		}
	}
	r.Resident = slices.Clone(s.Resident)
	for name, level := range r.Roles {
		if level < LevelMember {
			continue
		}
		if role, ok := team.Role(name); ok {
			r.delegates = append(r.delegates, delegation{name, role.DelegatesTo})
		}
	}
	return r, problems
}

// maxKeepDays is a hundred years: longer is always.
const maxKeepDays = 36525

// parseKeep reads how long the notes of the days are kept: 90d, 12h, 0
// (as a bot's conversations; the chat package is not imported, which
// imports the pipelines).
func parseKeep(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if s == "0" {
		return 0, nil
	}
	if d, ok := strings.CutSuffix(s, "d"); ok {
		n, err := strconv.Atoi(d)
		if err != nil || n <= 0 {
			return 0, fmt.Errorf("%q: days (90d), or a duration (12h)", s)
		}
		// More days than a duration holds would come out negative, and
		// trash every note.
		return time.Duration(min(n, maxKeepDays)) * 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%q: days (90d), or a duration (12h)", s)
	}
	return d, nil
}
