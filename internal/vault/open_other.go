//go:build !unix

package vault

import "os"

// openNoWait is os.Open where a file's open does not wait for a writer.
func openNoWait(name string) (*os.File, error) {
	return os.Open(name)
}
