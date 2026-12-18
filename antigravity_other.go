//go:build !darwin

package main

// Only the macOS desktop settings layout has been verified.
func antigravityDesktop() (source, session string) { return "", "" }
