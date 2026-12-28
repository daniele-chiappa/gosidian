package pipeline

import (
	"strings"
	"testing"
	"time"

	"github.com/gosidian/gosidian/internal/jobs"
)

func starlarkRun(t *testing.T, cfg Config, code string, want jobs.Status) jobs.Step {
	t.Helper()
	e, host := newEngine(t, cfg)
	host.notes["p/s.md"] = pipelineNote("nodes:\n  - id: s\n    use: starlark\n    with:\n      code: |\n        " +
		strings.ReplaceAll(code, "\n", "\n        "))
	run, _, err := e.Start(StartRequest{Path: "p/s.md", Trigger: TriggerManual})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, e, run.ID, want)
	return stepOf(t, e, run.ID, "s")
}

// A script's value that no JSON can hold fails its step, whatever its
// shape: it once took the whole server down.
func TestStarlark_AnOutputThatIsNoJSONFailsTheStep(t *testing.T) {
	for name, c := range map[string]struct{ code, want string }{
		"a list in itself":   {"x = []\nx.append(x)\noutput = x", "nests more than"},
		"a dict in itself":   {"x = {}\nx[\"a\"] = [x]\noutput = x", "nests more than"},
		"nested too deep":    {"x = []\nfor i in range(100000):\n    x = [x]\noutput = x", "nests more than"},
		"decoded too deep":   {"output = json.decode(\"[\" * 20000 + \"]\" * 20000)", "nests more than"},
		"encoded too deep":   {"x = []\nfor i in range(100000):\n    x = [x]\noutput = json.encode(x)", "nests more than"},
		"encoded in itself":  {"x = []\nx.append(x)\noutput = json.encode(x)", "nests more than"},
		"encoded too many":   {"x = [1]\nfor i in range(40):\n    x = [x, x]\noutput = json.encode(x)", "more than 10000000 values"},
		"larger than a step": {"x = [\"0123456789\"]\nfor i in range(40):\n    x = [x, x]\noutput = x", "at most 1048576 bytes"},
	} {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			st := starlarkRun(t, Config{}, c.code, jobs.Failed)
			if !strings.Contains(st.Error, c.want) {
				t.Errorf("error %q, want %q", st.Error, c.want)
			}
			// About a second alone; a busy machine under -race takes ten.
			if d := time.Since(start); d > 30*time.Second {
				t.Errorf("it took %s", d)
			}
		})
	}
}

// What fits passes as before: the nesting of a document, an output just
// under the limit, the json module's functions.
func TestStarlark_OutputsWithinTheLimits(t *testing.T) {
	for _, c := range []struct {
		cfg        Config
		code, want string
	}{
		{Config{}, "x = 1\nfor i in range(200):\n    x = [x]\noutput = x", strings.Repeat("[", 200) + "1" + strings.Repeat("]", 200)},
		{Config{MaxOutputBytes: 18}, "output = [\"01234567890\", 12]", `["01234567890",12]`},
		{Config{MaxOutputBytes: 21}, "output = {\"a\": [None, True, 1.5]}", `{"a":[null,true,1.5]}`},
		{Config{}, "output = json.decode('{\"a\": \"[[[\\\\\"[\"}')", `{"a":"[[[\"["}`},
		{Config{}, "output = json.decode('nope', default=3)", `3`},
		{Config{}, "output = json.encode({\"b\": (1, 2), \"a\": None})", `"{\"a\":null,\"b\":[1,2]}"`},
		{Config{}, "output = json.indent(json.encode([1]), indent=\"\")", `"[\n1\n]"`},
	} {
		if got := string(starlarkRun(t, c.cfg, c.code, jobs.Done).Output); got != c.want {
			t.Errorf("%s: output %s, want %s", c.code, got, c.want)
		}
	}
}
