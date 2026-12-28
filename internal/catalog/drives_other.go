//go:build !windows

package catalog

import (
	"os"
	"path/filepath"
	"strings"
)

// drives lists where USB sticks and network drives show up on macOS and Linux.
func drives() []string {
	user := filepath.Base(os.Getenv("HOME"))
	var out []string
	for _, dir := range []string{"/Volumes", "/media/" + user, "/run/media/" + user, "/mnt"} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue // not on this system
		}
		for _, e := range entries {
			// macOS keeps volumes of its own there too.
			system := strings.HasPrefix(e.Name(), ".") || strings.HasPrefix(e.Name(), "com.apple.")
			if e.IsDir() && !system {
				out = append(out, filepath.Join(dir, e.Name()))
			}
		}
	}
	return out
}
