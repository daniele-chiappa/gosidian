//go:build !unix

package vault

// syncDir does nothing where a folder cannot be synced on its own.
var syncDir = func(string) error { return nil }
