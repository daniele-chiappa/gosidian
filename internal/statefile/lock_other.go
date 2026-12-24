//go:build !(darwin || dragonfly || freebsd || linux || netbsd || openbsd)

package statefile

// Lock does nothing where there is no flock: two processes that change the
// file at the same moment can still drop one change.
func Lock(string) (unlock func(), err error) {
	return func() {}, nil
}
