package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestDemo makes everything once, where the programs for it are installed.
func TestDemo(t *testing.T) {
	if err := missing(); err != nil {
		t.Skip(err)
	}
	if testing.Short() {
		t.Skip("takes half a minute")
	}
	out := t.TempDir()
	if err := run(t.Context(), "../..", out, false, true); err == nil {
		t.Error("an empty folder is not up to date")
	}
	if err := run(t.Context(), "../..", out, false, false); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"demo.webp", "demo.avif", "import.webp", "units.webp", "unit.webp", "add.webp", "titlesheet.webp", "collection.webp", "dark.webp", "phone.webp"} {
		if fi, err := os.Stat(filepath.Join(out, f)); err != nil || fi.Size() < 5000 {
			t.Errorf("%s: %v", f, err)
		}
	}
	if err := run(t.Context(), "../..", out, false, true); err != nil {
		t.Error(err)
	}
}
