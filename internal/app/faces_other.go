//go:build !windows

package app

// osProcessAlive cannot tell here: the lease alone ends a face.
func osProcessAlive(int) bool { return true }
