package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInApp(t *testing.T) {
	if !inApp("/Applications/X.app/Contents/MacOS/x") || inApp("/usr/local/bin/x") {
		t.Error("cannot tell an app from a program")
	}
}

func TestRunApp(t *testing.T) {
	dir := t.TempDir()
	shown := make(chan string, 2)
	c := config{addr: "127.0.0.1:0", dir: dir, open: func(u string) error { shown <- u; return nil }}
	err := runApp(t.Context(), c, func(open, quit func(), stopped <-chan struct{}) {
		first := <-shown
		open() // Open in the menu
		if again := <-shown; again != first {
			t.Errorf("opened %s, then %s", first, again)
		}
		quit()
		<-stopped
	})
	if err != nil {
		t.Fatal(err)
	}
	said, err := os.ReadFile(filepath.Join(dir, "DiscSelector.log"))
	if err != nil || strings.Count(string(said), "running at") != 2 {
		t.Errorf("log: %s %v", said, err)
	}

	real, shownFile := start, ""
	t.Cleanup(func() { start = real })
	start = func(_ string, args []string) error { shownFile = args[len(args)-1]; return nil }
	c.folder = filepath.Dir(dir) // not empty, no catalog
	err = runApp(t.Context(), c, func(open, _ func(), stopped <-chan struct{}) {
		<-stopped
		open() // there is no page to show
	})
	if err == nil {
		t.Error("a folder without a catalog did not fail")
	}
	if said, err := os.ReadFile(shownFile); err != nil || !strings.Contains(string(said), "no catalog in") {
		t.Errorf("the user is not told why: %s %v", said, err)
	}
}
