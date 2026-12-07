package plugins

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
)

// SettingsSpec are a plugin's own settings (IMP-257), which the owner edits
// in a tab of gosidian's Settings: a form gosidian draws from Schema, read
// with the internal tool Get and saved with Set; Test, if any, checks the
// saved settings (that a service accepts a token, say). The values live in
// the plugin, never in gosidian.
//
// Schema is a JSON Schema object whose properties are strings, numbers,
// integers or booleans: a string may have an enum, a number a minimum and a
// maximum, and writeOnly marks a secret, which Get never gives back. title
// and description are in English; titles and descriptions give them in the
// other languages of the web UI.
//
// Get answers {values: {field: value}, secrets: {field: {set, updated}}};
// Set takes {values: {field: value}}, the fields changed alone; Test
// answers {ok, message}.
type SettingsSpec struct {
	Schema json.RawMessage `json:"schema"`
	Get    string          `json:"get"`
	Set    string          `json:"set"`
	Test   string          `json:"test,omitempty"`
}

// SettingsField is a field of a plugin's settings.
type SettingsField struct {
	Type         string            `json:"type"`
	Title        string            `json:"title,omitempty"`
	Description  string            `json:"description,omitempty"`
	Titles       map[string]string `json:"titles,omitempty"`
	Descriptions map[string]string `json:"descriptions,omitempty"`
	Enum         []any             `json:"enum,omitempty"`
	Minimum      *float64          `json:"minimum,omitempty"`
	Maximum      *float64          `json:"maximum,omitempty"`
	Secret       bool              `json:"writeOnly,omitempty"`
}

// The bounds of a plugin's settings: what a form shows, and what a save
// carries.
const (
	MaxSettingsFields  = 32
	MaxSettingsTitle   = 100
	MaxSettingsText    = 500
	MaxSettingsEnum    = 50
	MaxSettingsString  = 4096
	MaxSettingsRequest = 64 << 10
)

// settingsLangs are the languages of the web UI, which titles and
// descriptions may give.
var settingsLangs = map[string]bool{"en": true, "it": true, "es": true, "fr": true, "de": true}

// Fields reads the schema's fields, checked.
func (s *SettingsSpec) Fields() (map[string]SettingsField, error) {
	var schema struct {
		Type       string                   `json:"type"`
		Properties map[string]SettingsField `json:"properties"`
	}
	if err := json.Unmarshal(s.Schema, &schema); err != nil {
		return nil, fmt.Errorf("settings: the schema: %w", err)
	}
	if schema.Type != "object" {
		return nil, errors.New("settings: the schema is an object")
	}
	if len(schema.Properties) == 0 || len(schema.Properties) > MaxSettingsFields {
		return nil, fmt.Errorf("settings: from 1 to %d fields", MaxSettingsFields)
	}
	for name, f := range schema.Properties {
		if err := checkSettingsField(name, f); err != nil {
			return nil, fmt.Errorf("settings: field %q: %w", name, err)
		}
	}
	return schema.Properties, nil
}

func checkSettingsField(name string, f SettingsField) error {
	switch {
	case !nodeName.MatchString(name):
		return errors.New("a name of lower-case letters, digits and _")
	case f.Type != "string" && f.Type != "number" && f.Type != "integer" && f.Type != "boolean":
		return errors.New("a string, a number, an integer or a boolean")
	case f.Secret && f.Type != "string":
		return errors.New("only a string is a secret (writeOnly)")
	case len(f.Enum) > 0 && f.Type != "string":
		return errors.New("only a string has an enum")
	case len(f.Enum) > MaxSettingsEnum:
		return fmt.Errorf("at most %d values in the enum", MaxSettingsEnum)
	case (f.Minimum != nil || f.Maximum != nil) && f.Type != "number" && f.Type != "integer":
		return errors.New("only a number has a minimum and a maximum")
	case len(f.Title) > MaxSettingsTitle || len(f.Description) > MaxSettingsText:
		return fmt.Errorf("a title up to %d bytes, a description up to %d", MaxSettingsTitle, MaxSettingsText)
	}
	for _, e := range f.Enum {
		if s, ok := e.(string); !ok || len(s) > MaxSettingsString {
			return errors.New("an enum of strings")
		}
	}
	for _, words := range []map[string]string{f.Titles, f.Descriptions} {
		for lang := range words {
			if !settingsLangs[lang] {
				return fmt.Errorf("%q is no language of the web UI (en, it, es, fr, de)", lang)
			}
		}
	}
	for _, t := range f.Titles {
		if len(t) > MaxSettingsTitle {
			return fmt.Errorf("a title up to %d bytes", MaxSettingsTitle)
		}
	}
	for _, d := range f.Descriptions {
		if len(d) > MaxSettingsText {
			return fmt.Errorf("a description up to %d bytes", MaxSettingsText)
		}
	}
	return nil
}

// checkSettings checks a manifest's settings: the schema, and the tools
// that read, save and test them, internal tools of the manifest.
func (m *Manifest) checkSettings() error {
	s := m.Settings
	if s == nil {
		return nil
	}
	for _, t := range []struct {
		role, name string
		need       bool
	}{{"get", s.Get, true}, {"set", s.Set, true}, {"test", s.Test, false}} {
		if t.name == "" {
			if t.need {
				return fmt.Errorf("settings: %s names the internal tool that %s them", t.role, map[string]string{"get": "reads", "set": "saves"}[t.role])
			}
			continue
		}
		if tool, ok := m.Tool(t.name); !ok || !tool.Internal {
			return fmt.Errorf("settings: %s is %q, which is no internal tool of the manifest", t.role, t.name)
		}
	}
	_, err := s.Fields()
	return err
}

// CheckValues checks the values of a save: at least one, each a field of
// the schema, of its type and within its bounds.
func (s *SettingsSpec) CheckValues(values map[string]any) error {
	fields, err := s.Fields()
	if err != nil {
		return err
	}
	if len(values) == 0 {
		return errors.New("no field to save")
	}
	for name, v := range values {
		f, ok := fields[name]
		if !ok {
			return fmt.Errorf("%q is no field of the plugin's settings", name)
		}
		if err := checkSettingsValue(f, v); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}

func checkSettingsValue(f SettingsField, v any) error {
	switch f.Type {
	case "string":
		s, ok := v.(string)
		if !ok {
			return errors.New("a string")
		}
		if len(s) > MaxSettingsString {
			return fmt.Errorf("up to %d bytes", MaxSettingsString)
		}
		if len(f.Enum) > 0 {
			for _, e := range f.Enum {
				if e == s {
					return nil
				}
			}
			return errors.New("one of the values the plugin offers")
		}
	case "boolean":
		if _, ok := v.(bool); !ok {
			return errors.New("true or false")
		}
	case "number", "integer":
		n, ok := v.(float64)
		if !ok || math.IsNaN(n) || math.IsInf(n, 0) {
			return errors.New("a number")
		}
		if f.Type == "integer" && n != math.Trunc(n) {
			return errors.New("a whole number")
		}
		if f.Minimum != nil && n < *f.Minimum {
			return fmt.Errorf("at least %v", *f.Minimum)
		}
		if f.Maximum != nil && n > *f.Maximum {
			return fmt.Errorf("at most %v", *f.Maximum)
		}
	}
	return nil
}
