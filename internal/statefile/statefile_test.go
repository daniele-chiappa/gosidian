package statefile

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// A file replaced by a rename is changed even with the same modification
// time, as a CLI write in the same tick as the server's would be; the same
// file with another time is changed too; no file is gone.
func TestCheck(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tokens.json")
	if _, _, err := Read(path); !os.IsNotExist(err) {
		t.Fatalf("Read of no file: %v", err)
	}
	if changed, gone := Check(path, Stamp{}); changed || !gone {
		t.Errorf("no file: changed %v gone %v", changed, gone)
	}
	s, err := Write(path, []byte(`{"a":1}`), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if changed, gone := Check(path, s); changed || gone {
		t.Errorf("own write: changed %v gone %v", changed, gone)
	}
	data, rs, err := Read(path)
	if err != nil || string(data) != `{"a":1}` {
		t.Fatalf("Read = %q, %v", data, err)
	}
	if changed, _ := Check(path, rs); changed {
		t.Error("the file read is changed")
	}
	if changed, _ := Check(path, Stamp{}); !changed {
		t.Error("a file against no stamp is not changed")
	}

	// Another writer's rename, its time set back to the stamp's.
	other := filepath.Join(filepath.Dir(path), "other")
	if err := os.WriteFile(other, []byte(`{"a":2}`), 0o600); err != nil {
		t.Fatal(err)
	}
	mt := rs.info.ModTime()
	if err := os.Chtimes(other, mt, mt); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(other, path); err != nil {
		t.Fatal(err)
	}
	if changed, _ := Check(path, rs); !changed {
		t.Error("a file replaced with the same time is not changed")
	}

	// The same file and time, another size: an edit in place read halfway.
	_, rs, _ = Read(path)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(" ")
	f.Close()
	if err := os.Chtimes(path, rs.info.ModTime(), rs.info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if changed, _ := Check(path, rs); !changed {
		t.Error("a file with another size and the same time is not changed")
	}

	// The same file, another time.
	_, rs, _ = Read(path)
	if err := os.Chtimes(path, mt.Add(time.Second), mt.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if changed, _ := Check(path, rs); !changed {
		t.Error("a file with another time is not changed")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if changed, gone := Check(path, rs); changed || !gone {
		t.Errorf("removed: changed %v gone %v", changed, gone)
	}
}

// Write makes the folder, sets the mode (not the temporary file's 0600), and
// leaves no temporary file, also when writers race: each has its own, and
// the file is one of them whole.
func TestWrite(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	path := filepath.Join(dir, "auth.json")
	var wg sync.WaitGroup
	payloads := []string{`{"w":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`, `{"w":"b"}`}
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func(p string) {
			defer wg.Done()
			if _, err := Write(path, []byte(p), 0o640); err != nil {
				t.Error(err)
			}
		}(payloads[i%2])
	}
	wg.Wait()
	data, err := os.ReadFile(path)
	if err != nil || (string(data) != payloads[0] && string(data) != payloads[1]) {
		t.Errorf("after the race: %q, %v", data, err)
	}
	st, _ := os.Stat(path)
	if st.Mode().Perm() != 0o640 {
		t.Errorf("mode %v, want 0640", st.Mode().Perm())
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("files left: %v", names)
	}
}
