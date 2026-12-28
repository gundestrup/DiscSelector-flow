package main

import (
	"context"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
)

// inApp says whether the program at exe is the one inside a Mac app.
func inApp(exe string) bool {
	return strings.Contains(filepath.ToSlash(exe), ".app/Contents/MacOS/")
}

// menuFunc shows the menu until stopped is closed, as menubar.Run does.
type menuFunc func(open, quit func(), stopped <-chan struct{})

// runApp runs the program with a menu to open its page and to stop it. An app
// has no terminal, so what the program says goes to a file. When it cannot
// start, that file is shown: there is nothing else to see.
func runApp(ctx context.Context, c config, menu menuFunc) error {
	if err := os.MkdirAll(c.dir, 0o700); err != nil {
		return err
	}
	said := filepath.Join(c.dir, "DiscSelector.log")
	out, err := os.Create(said)
	if err != nil {
		return err
	}
	defer out.Close()
	c.out, c.howToStop = out, "Choose Quit on the page or in the menu bar to stop the program."
	log.SetOutput(io.MultiWriter(os.Stderr, out))
	defer log.SetOutput(os.Stderr)

	var url atomic.Value
	c.shown = func(u string) { url.Store(u) }
	ctx, quit := context.WithCancel(ctx)
	defer quit()
	stopped := make(chan struct{})
	var failed error
	go func() {
		defer close(stopped)
		if failed = run(ctx, c); failed != nil {
			log.Print(failed)
		}
	}()
	menu(func() {
		if u, ok := url.Load().(string); ok {
			c.show(u)
		}
	}, quit, stopped)
	<-stopped
	if failed != nil {
		return errors.Join(failed, start("open", []string{"-t", said}))
	}
	return nil
}
