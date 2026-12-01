package config

import (
	"strings"
	"testing"
)

// Two wrong values among the settings read from a map of variables: the
// same one is told at every start, the first by name.
func TestApplyEnvTellsTheSameWrongValue(t *testing.T) {
	t.Setenv("GOSIDIAN_IN_ZIP_MAX_BYTES", "lots")
	t.Setenv("GOSIDIAN_IN_RESERVE_BYTES", "-1")
	t.Setenv("GOSIDIAN_IN_MCP_MAX_FILE_BYTES", "x")
	for range 30 {
		err := Default().ApplyEnv()
		if err == nil || !strings.HasPrefix(err.Error(), "GOSIDIAN_IN_MCP_MAX_FILE_BYTES:") {
			t.Fatalf("%v, want GOSIDIAN_IN_MCP_MAX_FILE_BYTES's error every time", err)
		}
	}
}

// Git sync's durations name their variable when they are wrong, as every
// other setting does: the log said only "time: invalid duration".
func TestApplyEnvGitDurationsNameTheirVariable(t *testing.T) {
	for _, name := range []string{"GOSIDIAN_GIT_DEBOUNCE", "GOSIDIAN_GIT_MAX_WAIT"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(name, "soon")
			if err := Default().ApplyEnv(); err == nil || !strings.Contains(err.Error(), name) {
				t.Errorf("%v, want an error naming %s", err, name)
			}
		})
	}
}
