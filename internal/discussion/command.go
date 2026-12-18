package discussion

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// The commands a message's first line may give (phase 3): from the
// conversation to the work.
const (
	// CmdTask creates a task of the team for a role: /task @role title,
	// the lines after it its body.
	CmdTask = "task"
	// CmdDecide writes a decision in the discussion's note: /decide text.
	CmdDecide = "decide"
	// CmdClose closes the discussion with a summary: /close text.
	CmdClose = "close"
)

// Command is a command of a message.
type Command struct {
	Kind string `json:"kind"`
	// Role, Title and Body are a task's.
	Role  string `json:"role,omitempty"`
	Title string `json:"title,omitempty"`
	Body  string `json:"body,omitempty"`
	// Text is a decision's or a summary's.
	Text string `json:"text,omitempty"`
}

var taskLine = regexp.MustCompile(`^/task\s+@([a-z][a-z0-9-]*)\s+(\S.*)$`)

// ErrCommand is a command that does not read.
var ErrCommand = errors.New("a command")

// ParseCommand reads the command of a message's text, from its first line:
// ok is false for a message without one. A first line that starts with
// /task, /decide or /close and does not read is an error.
func ParseCommand(text string) (Command, bool, error) {
	first, rest, _ := strings.Cut(strings.TrimSpace(text), "\n")
	first = strings.TrimSpace(first)
	word, arg, _ := strings.Cut(first, " ")
	arg = strings.TrimSpace(arg)
	switch word {
	case "/task":
		m := taskLine.FindStringSubmatch(first)
		if m == nil {
			return Command{}, true, fmt.Errorf("%w: /task @role title, then the task's body on the lines after it", ErrCommand)
		}
		return Command{Kind: CmdTask, Role: m[1], Title: strings.TrimSpace(m[2]), Body: strings.TrimSpace(rest)}, true, nil
	case "/decide", "/close":
		body := strings.TrimSpace(strings.TrimSpace(arg) + "\n" + rest)
		if body == "" {
			return Command{}, true, fmt.Errorf("%w: %s and its text", ErrCommand, word)
		}
		return Command{Kind: strings.TrimPrefix(word, "/"), Text: body}, true, nil
	}
	return Command{}, false, nil
}

// MayCommand says whether author may give c: a task for a role, people
// and the roles that delegate to it; a decision and a closing, the chair
// and level 100.
func (r Roster) MayCommand(author Author, c Command) error {
	switch c.Kind {
	case CmdTask:
		if _, ok := r.Roles[c.Role]; !ok {
			return fmt.Errorf("/task: %s is no role of the discussion", c.Role)
		}
		if author.Person {
			return nil
		}
		for _, d := range r.delegates {
			if d.role == author.Name && slices.Contains(d.to, c.Role) {
				return nil
			}
		}
		return fmt.Errorf("/task: %s does not give tasks to %s (delegates_to)", author.Name, c.Role)
	case CmdDecide, CmdClose:
		if author.Level < LevelChair {
			return fmt.Errorf("/%s: only the chair and the people at level 100 decide and close", c.Kind)
		}
	}
	return nil
}

// The sections of the discussion's note the commands write.
const (
	DecisionsHeading = "## Decisions"
	SummaryHeading   = "## Summary"
)

// AddDecision adds a decision to the section Decisions of a note's body,
// at its end, the section made at the note's end when it is not there.
func AddDecision(body []byte, at time.Time, author, text string) []byte {
	line := fmt.Sprintf("- %s — %s (%s)", at.Format("2006-01-02 15:04"), oneLine(text), author)
	return appendToSection(body, DecisionsHeading, line)
}

// SetSummary puts text as the section Summary of a note's body: in place of
// the one there, or at the note's end.
func SetSummary(body []byte, text string) []byte {
	s := string(body)
	start, end, ok := section(s, SummaryHeading)
	block := SummaryHeading + "\n\n" + strings.TrimSpace(text) + "\n"
	if !ok {
		return []byte(strings.TrimRight(s, "\n") + "\n\n" + block)
	}
	return []byte(s[:start] + block + sep(s[end:]) + s[end:])
}

func appendToSection(body []byte, heading, line string) []byte {
	s := string(body)
	start, end, ok := section(s, heading)
	if !ok {
		return []byte(strings.TrimRight(s, "\n") + "\n\n" + heading + "\n\n" + line + "\n")
	}
	head := strings.TrimRight(s[start:end], "\n")
	return []byte(s[:start] + head + "\n" + line + "\n" + sep(s[end:]) + s[end:])
}

// section is where the section under heading starts and ends in s: from
// its heading to the next heading of its level or above, or the end.
func section(s, heading string) (int, int, bool) {
	at := -1
	for i := 0; i < len(s); {
		j := strings.IndexByte(s[i:], '\n')
		line := s[i:]
		if j >= 0 {
			line = s[i : i+j]
		}
		if at < 0 && strings.TrimRight(line, " ") == heading {
			at = i
		} else if at >= 0 && (strings.HasPrefix(line, "## ") || strings.HasPrefix(line, "# ")) {
			return at, i, true
		}
		if j < 0 {
			break
		}
		i += j + 1
	}
	return at, len(s), at >= 0
}

// sep is the blank line a section needs before what follows it.
func sep(rest string) string {
	if rest == "" {
		return ""
	}
	return "\n"
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
