package calendar

import (
	"bytes"
	"fmt"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/gosidian/gosidian/internal/parser"
)

// NoteImport is an .ics file imported into the text of a note.
type NoteImport struct {
	*ImportResult
	// Content is the note's new text.
	Content []byte `json:"-"`
	// Block is the 1-based line of the block's fence in the new text;
	// NewBlock says the block was added at the end of the note.
	Block    int  `json:"block"`
	NewBlock bool `json:"new_block,omitempty"`
	// Comments says the block had comments, which a calendar written
	// again does not keep.
	Comments bool `json:"comments_dropped,omitempty"`
	// Events is how many events the calendar has now.
	Events int `json:"events"`
}

// ImportIntoNote adds the events of an .ics file to the first calendar of
// a note's text, written again in its full form, or to a calendar added at
// the end of the note when it has none.
func ImportIntoNote(content, ics []byte) (*NoteImport, error) {
	blocks := parser.FindFenced(content, Lang)
	var into *Calendar
	if len(blocks) > 0 {
		c, problems := Parse(blocks[0].Spec)
		if c == nil {
			return nil, fmt.Errorf("the note's calendar does not read (%s): correct it first", problems[0])
		}
		into = c
	}
	res, err := ImportICS(ics, into)
	if err != nil {
		return nil, err
	}
	src := Write(res.Calendar)
	if len(src) > MaxBytes {
		return nil, fmt.Errorf("the calendar would be %d bytes, at most %d: import fewer events", len(src), MaxBytes)
	}
	out := &NoteImport{ImportResult: res, Events: len(res.Calendar.Events)}
	var b bytes.Buffer
	if len(blocks) == 0 {
		b.Write(content)
		if len(content) > 0 && !bytes.HasSuffix(content, []byte("\n")) {
			b.WriteByte('\n')
		}
		if len(content) > 0 {
			b.WriteByte('\n')
		}
		out.Block, out.NewBlock = bytes.Count(b.Bytes(), []byte("\n"))+1, true
		b.WriteString("```" + Lang + "\n" + src + "```\n")
	} else {
		blk := blocks[0]
		inner := blk.Start + bytes.IndexByte(content[blk.Start:], '\n') + 1
		b.Write(content[:inner])
		b.WriteString(src)
		b.Write(content[inner+len(blk.Spec):])
		out.Block = bytes.Count(content[:blk.Start], []byte("\n")) + 1
		out.Comments = HasComments(blk.Spec)
	}
	out.Content = b.Bytes()
	return out, nil
}

// HasComments says a calendar's YAML has comments.
func HasComments(src string) bool {
	if !strings.Contains(src, "#") {
		return false
	}
	var doc yaml.Node
	if yaml.Unmarshal([]byte(src), &doc) != nil {
		return false
	}
	var walk func(n *yaml.Node) bool
	walk = func(n *yaml.Node) bool {
		if n.HeadComment != "" || n.LineComment != "" || n.FootComment != "" {
			return true
		}
		for _, c := range n.Content {
			if walk(c) {
				return true
			}
		}
		return false
	}
	return walk(&doc)
}
