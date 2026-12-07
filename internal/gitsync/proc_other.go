//go:build !unix

package gitsync

import "os/exec"

// stopGroup leaves c as it is where there are no process groups (Windows):
// the context kills git alone, and WaitDelay lets go of the pipes that a
// helper still holds.
func stopGroup(*exec.Cmd) {}
