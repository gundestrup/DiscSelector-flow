//go:build darwin && cgo

// Package menubar puts the program in the menu bar of a Mac, so that it can be
// seen to run, and be stopped.
package menubar

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework Cocoa
#include "menubar.h"
*/
import "C"

import "runtime"

// AppKit only works on the thread the program started on.
func init() { runtime.LockOSThread() }

var open, quit func()

// Run shows the icon until stopped is closed. It must be called from main.
// Choosing Open, or opening the app again, calls onOpen. Choosing Quit, or
// macOS asking the app to end, calls onQuit, which must lead to stopped closing.
func Run(onOpen, onQuit func(), stopped <-chan struct{}) {
	open, quit = onOpen, onQuit
	go func() {
		<-stopped
		C.menubarStop()
	}()
	C.menubarRun()
}

//export menubarOpen
func menubarOpen() { go open() }

//export menubarQuit
func menubarQuit() { go quit() }
