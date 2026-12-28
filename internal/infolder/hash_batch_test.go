package infolder

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"testing"
)

// The hashes are written many at a time: every file has its own, on both
// sides of a transaction's end.
func TestHash_ManyFiles(t *testing.T) {
	f := newFixture(t)
	n := hashBatch + 3
	for i := range n {
		f.write(t, fmt.Sprintf("p/IN/a/f%d.txt", i), fmt.Sprint("text ", i))
	}
	if err := f.s.Scan("p"); err != nil {
		t.Fatal(err)
	}
	for i := range n {
		sum := sha256.Sum256([]byte(fmt.Sprint("text ", i)))
		p := fmt.Sprintf("p/IN/a/f%d.txt", i)
		if got, err := f.s.Store().File("p", p); err != nil || got.SHA256 != hex.EncodeToString(sum[:]) {
			t.Fatalf("%s: %q, %v", p, got.SHA256, err)
		}
	}
}
