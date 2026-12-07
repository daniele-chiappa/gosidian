package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
	for _, name := range []string{"GOSIDIAN_GIT_DEBOUNCE", "GOSIDIAN_GIT_MAX_WAIT", "GOSIDIAN_GIT_PUSH_TIMEOUT"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(name, "soon")
			if err := Default().ApplyEnv(); err == nil || !strings.Contains(err.Error(), name) {
				t.Errorf("%v, want an error naming %s", err, name)
			}
		})
	}
}

// Spaces around a value, a line end from an env file among them, are not
// part of it (IMP-253): a boolean with one was off in silence, a number, a
// duration or a choice was refused. A password keeps them: they may be its.
func TestApplyEnvTrimsTheValues(t *testing.T) {
	for k, v := range map[string]string{
		"GOSIDIAN_GIT_ENABLED":                " true ",
		"GOSIDIAN_GIT_DEBOUNCE":               " 7s",
		"GOSIDIAN_GIT_BRANCH":                 " trunk ",
		"GOSIDIAN_LOGIN_MAX_FAILURES":         "9 ",
		"GOSIDIAN_OPEN_MODE":                  " readonly\n",
		"GOSIDIAN_AGENTS_MAX_TASKS":           " 50 ",
		"GOSIDIAN_TRASH_ENABLED":              "false\r\n",
		"GOSIDIAN_LDAP_BIND_PASSWORD":         " pass word ",
		"GOSIDIAN_SELF_IMPROVE_SMTP_PASSWORD": "\tsecret ",
	} {
		t.Setenv(k, v)
	}
	c := Default()
	if err := c.ApplyEnv(); err != nil {
		t.Fatal(err)
	}
	if !c.Git.Enabled || c.Git.Debounce != 7*time.Second || c.Git.Branch != "trunk" {
		t.Errorf("git: enabled %v, debounce %s, branch %q", c.Git.Enabled, c.Git.Debounce, c.Git.Branch)
	}
	if c.Webauth.LoginMaxFailures != 9 || c.Webauth.OpenMode != "readonly" {
		t.Errorf("webauth: max failures %d, open mode %q", c.Webauth.LoginMaxFailures, c.Webauth.OpenMode)
	}
	if c.Agents.MaxTasks != 50 || c.Trash.Enabled {
		t.Errorf("agents' max tasks %d, trash %v", c.Agents.MaxTasks, c.Trash.Enabled)
	}
	if c.LDAP.BindPassword != " pass word " || c.SelfImprove.SMTPPassword != "\tsecret " {
		t.Errorf("a password lost its spaces: %q %q", c.LDAP.BindPassword, c.SelfImprove.SMTPPassword)
	}
}

// open_mode is checked in the file too (IMP-253): only the variable was,
// and a value in the file other than off and readonly was off in silence.
func TestOpenModeInTheFile(t *testing.T) {
	t.Setenv("GOSIDIAN_OPEN_MODE", "")
	for body, ok := range map[string]bool{`open_mode = "readonly"`: true, `open_mode = "off"`: true, `open_mode = "ReadOnly"`: false, `open_mode = "on"`: false} {
		t.Run(body, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "config.toml")
			if err := os.WriteFile(p, []byte("[webauth]\n"+body+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			c, err := Load(p)
			if err != nil {
				t.Fatal(err)
			}
			err = c.ApplyEnv()
			if ok && err != nil {
				t.Errorf("refused: %v", err)
			}
			if !ok && (err == nil || !strings.Contains(err.Error(), "[webauth] open_mode")) {
				t.Errorf("%v, want an error naming [webauth] open_mode", err)
			}
		})
	}
}
