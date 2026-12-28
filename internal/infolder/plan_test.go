package infolder

import (
	"path/filepath"
	"strings"
	"testing"
)

// The window of the IN folder reads one index: the counts and the folders
// from it alone, and a folder's files in their order.
func TestStore_WindowReadsItsIndex(t *testing.T) {
	st, err := OpenStore(filepath.Join(t.TempDir(), "in.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for q, want := range map[string]string{
		"SELECT count(*), sum(size), sum(status = 'new') FROM files WHERE project = ?":                   "COVERING INDEX files_folder (project=?)",
		"SELECT dir, count(*), sum(size), sum(status = 'new') FROM files WHERE project = ? GROUP BY dir": "COVERING INDEX files_folder (project=?)",
		"SELECT sha256 FROM files WHERE project = ? AND dir = ? AND path > ? ORDER BY path LIMIT ?":      "INDEX files_folder (project=? AND dir=? AND path>?)",
	} {
		args := make([]any, strings.Count(q, "?"))
		for i := range args {
			args[i] = ""
		}
		rows, err := st.db.Query("EXPLAIN QUERY PLAN "+q, args...)
		if err != nil {
			t.Fatal(err)
		}
		var plan []string
		for rows.Next() {
			var id, parent, unused int
			var detail string
			if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
				t.Fatal(err)
			}
			plan = append(plan, detail)
		}
		rows.Close()
		if len(plan) != 1 || !strings.Contains(plan[0], want) {
			t.Errorf("%s: %q, want %s", q, plan, want)
		}
	}
}
