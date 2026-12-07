package plugins

import (
	"encoding/json"
	"strings"
	"testing"
)

// A plugin's own settings (IMP-257): a form gosidian draws from the
// manifest's schema, read and saved through internal tools of the plugin.
func TestManifest_Settings(t *testing.T) {
	tools := []any{
		map[string]any{"name": "settings_get", "access": "read", "internal": true},
		map[string]any{"name": "settings_set", "access": "write", "internal": true},
		map[string]any{"name": "settings_test", "access": "read", "internal": true},
		map[string]any{"name": "sync_status", "access": "read"},
	}
	schema := func(props map[string]any) map[string]any {
		return map[string]any{"type": "object", "properties": props}
	}
	fields := map[string]any{
		"app_token":   map[string]any{"type": "string", "writeOnly": true, "title": "App Token", "description": "From the Zepp app."},
		"user_id":     map[string]any{"type": "string", "title": "User ID", "titles": map[string]any{"it": "ID utente"}, "descriptions": map[string]any{"it": "Dall'app Zepp."}},
		"region_host": map[string]any{"type": "string", "enum": []any{"", "https://api-mifit-de2.huami.com"}},
		"days":        map[string]any{"type": "integer", "minimum": 1, "maximum": 90},
		"ratio":       map[string]any{"type": "number"},
		"routes":      map[string]any{"type": "boolean"},
	}
	manifest := func(settings map[string]any) []byte {
		b, _ := json.Marshal(map[string]any{"name": "zepp", "version": "0.4.0", "gosidian": 1, "tools": tools,
			"settings": settings, "permissions": map[string]any{"files": false, "network": []string{}}})
		return b
	}
	good := func(change map[string]any) map[string]any {
		s := map[string]any{"schema": schema(fields), "get": "settings_get", "set": "settings_set", "test": "settings_test"}
		for k, v := range change {
			s[k] = v
		}
		return s
	}

	man, err := ParseManifest(manifest(good(nil)), "zepp")
	if err != nil {
		t.Fatalf("a manifest with settings: %v", err)
	}
	if s := man.Settings; s == nil || s.Get != "settings_get" || s.Set != "settings_set" || s.Test != "settings_test" {
		t.Fatalf("settings %+v", man.Settings)
	}
	f, err := man.Settings.Fields()
	if err != nil {
		t.Fatal(err)
	}
	if !f["app_token"].Secret || f["user_id"].Secret || f["user_id"].Titles["it"] != "ID utente" || f["days"].Type != "integer" {
		t.Errorf("fields %+v", f)
	}
	if man, err := ParseManifest(manifest(good(map[string]any{"test": ""})), "zepp"); err != nil || man.Settings.Test != "" {
		t.Errorf("settings without a test: %v", err)
	}

	for name, change := range map[string]map[string]any{
		"get names no tool":     {"get": "nope"},
		"set is not internal":   {"set": "sync_status"},
		"no set":                {"set": ""},
		"the schema an array":   {"schema": map[string]any{"type": "array"}},
		"no field":              {"schema": schema(map[string]any{})},
		"a nested object":       {"schema": schema(map[string]any{"x": map[string]any{"type": "object"}})},
		"a list":                {"schema": schema(map[string]any{"x": map[string]any{"type": "array"}})},
		"a secret number":       {"schema": schema(map[string]any{"x": map[string]any{"type": "integer", "writeOnly": true}})},
		"an enum of numbers":    {"schema": schema(map[string]any{"x": map[string]any{"type": "string", "enum": []any{1, 2}}})},
		"a language not shown":  {"schema": schema(map[string]any{"x": map[string]any{"type": "string", "titles": map[string]any{"pt": "x"}}})},
		"a field name":          {"schema": schema(map[string]any{"App-Token": map[string]any{"type": "string"}})},
		"a title past its size": {"schema": schema(map[string]any{"x": map[string]any{"type": "string", "title": strings.Repeat("t", 101)}})},
	} {
		if _, err := ParseManifest(manifest(good(change)), "zepp"); err == nil || !strings.Contains(err.Error(), "settings") {
			t.Errorf("%s: %v, want an error about the settings", name, err)
		}
	}

	// The values the owner saves: the changed fields alone, each of its type.
	if err := man.Settings.CheckValues(map[string]any{"app_token": "abc", "routes": true}); err != nil {
		t.Errorf("two fields: %v", err)
	}
	if err := man.Settings.CheckValues(map[string]any{"days": float64(30), "ratio": 0.5, "region_host": ""}); err != nil {
		t.Errorf("numbers and an enum: %v", err)
	}
	for name, values := range map[string]map[string]any{
		"a field the schema lacks":  {"password": "x"},
		"a string for an integer":   {"days": "30"},
		"a fraction for an integer": {"days": 1.5},
		"below the minimum":         {"days": float64(0)},
		"past the maximum":          {"days": float64(91)},
		"outside the enum":          {"region_host": "https://evil.example"},
		"a number for a boolean":    {"routes": float64(1)},
		"a string past its size":    {"user_id": strings.Repeat("x", MaxSettingsString+1)},
		"nothing":                   {},
	} {
		if err := man.Settings.CheckValues(values); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
