package main

import (
	"io"
	"os"
	"strings"
	"testing"

	"github.com/gosidian/gosidian/internal/plugins"
)

// plugin show names a manifest's apps, with the address each frames, for
// the owner to read before accepting it (IMP-226).
func TestPrintManifest_Apps(t *testing.T) {
	m, err := plugins.ParseManifest([]byte(`{"name":"layout","version":"0.1.0","gosidian":1,
		"apps":[{"name":"layout","title":"Impaginazione","url":"https://layout.example.com/app/","alt_urls":["http://127.0.0.1:8099/app/"],"note_type":"layout","bridge":"layout/1",
		"engine":"designcraft v0.17.0","description":"Opens and saves a layout note"}],"permissions":{"files":false,"network":[]}}`), "layout")
	if err != nil {
		t.Fatal(err)
	}
	r, w, _ := os.Pipe()
	stdout := os.Stdout
	os.Stdout = w
	printManifest(m)
	os.Stdout = stdout
	w.Close()
	out, _ := io.ReadAll(r)
	for _, want := range []string{"Apps", "layout/layout", "notes type: layout", "bridge layout/1", "https://layout.example.com/app/", "http://127.0.0.1:8099/app/", "designcraft v0.17.0", "Opens and saves a layout note"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("plugin show lacks %q:\n%s", want, out)
		}
	}
}

// plugin show says which block of the notes an app of block/1 saves
// (IMP-260): the one app the owner lets write.
func TestPrintManifest_BlockApp(t *testing.T) {
	m, err := plugins.ParseManifest([]byte(`{"name":"gesto","version":"0.1.0","gosidian":1,
		"apps":[{"name":"gesto","title":"Gesto","url":"https://gesto.example.com/app/","note_type":"gesto","bridge":"block/1","block":"gesto","inline":true}],
		"permissions":{"files":false,"network":[]}}`), "gesto")
	if err != nil {
		t.Fatal(err)
	}
	r, w, _ := os.Pipe()
	stdout := os.Stdout
	os.Stdout = w
	printManifest(m)
	os.Stdout = stdout
	w.Close()
	out, _ := io.ReadAll(r)
	for _, want := range []string{"gesto/gesto, notes type: gesto, bridge block/1", "saves the notes' ```gesto block", "draws the ```gesto blocks inside the notes too", "https://gesto.example.com/app/"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("plugin show lacks %q:\n%s", want, out)
		}
	}
}

// plugin show says an app of convert/1 gets documents and opens no notes
// (IMP-254).
func TestPrintManifest_ConvertApp(t *testing.T) {
	m, err := plugins.ParseManifest([]byte(`{"name":"conv","version":"0.1.0","gosidian":1,
		"apps":[{"name":"browser","title":"Conv","url":"https://conv.example.com/browser/","bridge":"convert/1"}],
		"permissions":{"files":false,"network":[]}}`), "conv")
	if err != nil {
		t.Fatal(err)
	}
	r, w, _ := os.Pipe()
	stdout := os.Stdout
	os.Stdout = w
	printManifest(m)
	os.Stdout = stdout
	w.Close()
	out, _ := io.ReadAll(r)
	if !strings.Contains(string(out), "conv/browser, documents converted in the browser, bridge convert/1") || strings.Contains(string(out), "notes type: ,") {
		t.Errorf("plugin show of a convert/1 app:\n%s", out)
	}
}

// plugin show names a manifest's settings (IMP-257): the fields the owner
// edits in the Settings, the secrets among them, and the tools behind.
func TestPrintManifest_Settings(t *testing.T) {
	m, err := plugins.ParseManifest([]byte(`{"name":"zepp","version":"0.4.0","gosidian":1,
		"tools":[{"name":"settings_get","access":"read","internal":true},{"name":"settings_set","access":"write","internal":true}],
		"settings":{"get":"settings_get","set":"settings_set","schema":{"type":"object","properties":{
			"app_token":{"type":"string","writeOnly":true,"title":"App Token"},"user_id":{"type":"string"}}}},
		"permissions":{"files":false,"network":[]}}`), "zepp")
	if err != nil {
		t.Fatal(err)
	}
	r, w, _ := os.Pipe()
	stdout := os.Stdout
	os.Stdout = w
	printManifest(m)
	os.Stdout = stdout
	w.Close()
	out, _ := io.ReadAll(r)
	for _, want := range []string{"Settings (the owner edits them in the Settings, tab zepp", "app_token (secret: the plugin keeps it, gosidian never shows it)", "user_id", "read with settings_get, saved with settings_set"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("plugin show lacks %q:\n%s", want, out)
		}
	}
}
