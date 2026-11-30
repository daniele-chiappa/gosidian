package calendar

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"github.com/gosidian/gosidian/internal/clock"
)

// expected.json beside the examples says what this reader makes of each of
// them: the problems with their lines, the text, and the times from
// 2026-11-01 to 2027-03-31 in the instance's zone Europe/Rome.
// plancia-calendar is checked against the same file: its reader gives the
// same problems, its views draw these times. UPDATE_EXPECTED=1 rewrites it.
type expectedProblem struct {
	Line    int    `json:"line"`
	Message string `json:"message"`
}

type expectedExample struct {
	Problems []expectedProblem `json:"problems"`
	Text     string            `json:"text,omitempty"`
	Times    []Time            `json:"times,omitempty"`
}

func TestExamplesExpected(t *testing.T) {
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	defer clock.SetLocation(rome)()
	root := filepath.Join("..", "..", "docs", "calendars", "examples")
	from, to := Date{2026, time.November, 1}, Date{2027, time.March, 31}
	got := map[string]expectedExample{}
	for _, dir := range []string{"valid", "invalid"} {
		files, _ := filepath.Glob(filepath.Join(root, dir, "*.yaml"))
		if len(files) == 0 {
			t.Fatalf("no examples in %s", dir)
		}
		for _, f := range files {
			src, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			c, problems := Parse(string(src))
			ex := expectedExample{Problems: []expectedProblem{}, Text: Text(c)}
			for _, p := range problems {
				ex.Problems = append(ex.Problems, expectedProblem{p.Line, p.Msg})
			}
			if dir == "valid" && len(problems) > 0 {
				t.Errorf("%s: %v", f, problems)
			}
			if dir == "invalid" && len(problems) == 0 {
				t.Errorf("%s has no problem", f)
			}
			if c != nil {
				occ, _ := c.Between(from, to, 0)
				for _, o := range occ {
					ex.Times = append(ex.Times, c.TimeOf(o))
				}
			}
			got[dir+"/"+filepath.Base(f)] = ex
		}
	}
	keys := make([]string, 0, len(got))
	for k := range got {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var buf bytes.Buffer
	buf.WriteString("{\n")
	for i, k := range keys {
		v, _ := json.Marshal(got[k])
		var pretty bytes.Buffer
		_ = json.Indent(&pretty, v, "  ", "  ")
		kj, _ := json.Marshal(k)
		buf.WriteString("  " + string(kj) + ": " + pretty.String())
		if i < len(keys)-1 {
			buf.WriteString(",")
		}
		buf.WriteString("\n")
	}
	buf.WriteString("}\n")
	path := filepath.Join(root, "expected.json")
	if os.Getenv("UPDATE_EXPECTED") == "1" {
		if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (UPDATE_EXPECTED=1 writes it)", err)
	}
	if !bytes.Equal(want, buf.Bytes()) {
		t.Errorf("the examples read otherwise than expected.json says: check the change, then UPDATE_EXPECTED=1")
	}
}
