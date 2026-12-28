//go:build !darwin || !cgo

// Package menubar puts the program in the menu bar of a Mac, so that it can be
// seen to run, and be stopped.
package menubar

// Run has no menu bar to use here: it only waits until stopped is closed.
func Run(_, _ func(), stopped <-chan struct{}) { <-stopped }
