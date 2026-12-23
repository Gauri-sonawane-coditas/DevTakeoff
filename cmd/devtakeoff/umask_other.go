//go:build !unix

package main

// setUmask is a no-op where umask does not exist.
func setUmask(mask int) int { return mask }
