package discussion

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/gosidian/gosidian/internal/fleet"
)

// The priorities of a message; normal is written as none.
const (
	PriorityLow    = "low"
	PriorityNormal = "normal"
	PriorityHigh   = "high"
)

// MaxText is the longest text of one message, in bytes.
const MaxText = 16 << 10

// Message is one message of a discussion. ID orders the messages by time
// and is the cursor of a read.
type Message struct {
	ID     string    `json:"id"`
	At     time.Time `json:"at"`
	Author string    `json:"author"`
	Person bool      `json:"person,omitempty"`
	// System is a message of the server's own: a limit reached.
	System   bool     `json:"system,omitempty"`
	By       string   `json:"by,omitempty"`
	Level    int      `json:"level"`
	To       []string `json:"to,omitempty"`
	Re       string   `json:"re,omitempty"`
	Priority string   `json:"priority,omitempty"`
	Text     string   `json:"text"`
}

// marker opens a message in a day's note: an HTML comment with the
// message's fields, which the rendered note does not show.
const marker = "<!-- discussion:message "

var (
	idRe      = regexp.MustCompile(`^\d{8}-\d{6}\.\d{3}-[0-9a-f]{4}$`)
	mentionRe = regexp.MustCompile(`(^|[^\w@./-])@([a-z][a-z0-9_.-]*[a-z0-9]|[a-z])`)
)

// ValidID says whether id reads as a message's id.
func ValidID(id string) bool { return idRe.MatchString(id) }

// NewID is the id of a message written at t: its time to the millisecond,
// then four random hex digits.
func NewID(t time.Time) string {
	var b [2]byte
	_, _ = rand.Read(b[:])
	return t.Format(idTime) + "-" + hex.EncodeToString(b[:])
}

// idTime is how the time of an id is written.
const idTime = "20060102-150405.000"

// IDAfter is id when it comes after last, the id of the message before it
// in the note, else one a millisecond after last: the messages are read by
// their ids, and the one of a writer that waited for another, or of the
// hour the clock repeats, would stand behind a reader's cursor.
func IDAfter(id, last string) string {
	if id > last || !ValidID(last) {
		return id
	}
	t, err := time.Parse(idTime, last[:len(idTime)])
	if err != nil {
		return id
	}
	return t.Add(time.Millisecond).Format(idTime) + id[len(idTime):]
}

// Mentions are the names text mentions (@name) that the roster knows, in
// their order, each once.
func (r Roster) Mentions(text string) []string {
	var out []string
	for _, m := range mentionRe.FindAllStringSubmatch(strings.ToLower(text), -1) {
		n := m[2]
		if r.Mentionable(n) && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

// DayPath is the note of the messages of folder written on t's day.
func DayPath(folder string, t time.Time) string {
	return folder + "/" + t.Format("2006-01-02") + ".md"
}

// NewDay is the beginning of the note of a discussion's messages of a day.
func NewDay(discussion string, day time.Time) []byte {
	title := strings.TrimSuffix(path.Base(discussion), path.Ext(discussion))
	return fmt.Appendf(nil, "---\ntype: %s\ndiscussion: %q\ndate: %s\n---\n\n# %s — %s\n",
		DayType, fleet.Link(discussion), day.Format("2006-01-02"), title, day.Format("2006-01-02"))
}

// Render is a message as its day's note holds it: the marker with its
// fields, a line people read (author, time, mentions), then its text. A
// line of the text that would open a message is written with a backslash
// before it, which the rendered note does not show.
func Render(m Message) []byte {
	fields := m
	fields.Text = ""
	js, _ := json.Marshal(struct {
		Message
		Text string `json:"text,omitempty"`
	}{Message: fields})
	var b strings.Builder
	b.WriteString("\n")
	b.WriteString(marker)
	b.Write(js)
	b.WriteString(" -->\n**")
	b.WriteString(m.Author)
	b.WriteString("** · ")
	b.WriteString(m.At.Format("15:04"))
	if m.Priority == PriorityHigh {
		b.WriteString(" · priority high")
	}
	if len(m.To) > 0 {
		b.WriteString(" → @")
		b.WriteString(strings.Join(m.To, " @"))
	}
	b.WriteString("\n\n")
	for line := range strings.SplitSeq(strings.TrimRight(m.Text, "\n"), "\n") {
		if strings.HasPrefix(line, marker) || strings.HasPrefix(line, `\`+marker) {
			b.WriteString(`\`)
		}
		b.WriteString(line)
		b.WriteString("\n")
	}
	return []byte(b.String())
}

// ParseDay reads the messages of a day's note, in its order. A marker that
// does not read is skipped, with the text under it.
func ParseDay(body []byte) []Message {
	var out []Message
	var cur *Message
	var text []string
	header := false
	flush := func() {
		if cur != nil {
			cur.Text = strings.Trim(strings.Join(text, "\n"), "\n")
			out = append(out, *cur)
		}
		cur, text = nil, nil
	}
	for line := range strings.SplitSeq(string(body), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.HasPrefix(line, marker) && strings.HasSuffix(line, " -->") {
			flush()
			var m Message
			if err := json.Unmarshal([]byte(strings.TrimSuffix(strings.TrimPrefix(line, marker), " -->")), &m); err == nil && ValidID(m.ID) {
				cur, header = &m, true
			}
			continue
		}
		if cur == nil {
			continue
		}
		if header {
			// The line people read: the fields say it already.
			header = false
			continue
		}
		if strings.HasPrefix(line, `\`+marker) || strings.HasPrefix(line, `\\`+marker) {
			line = line[1:]
		}
		text = append(text, line)
	}
	flush()
	return out
}
