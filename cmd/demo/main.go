// Demo makes the pictures and the animation in the README. It runs the real
// program with made-up discs in an installed Chrome without a window, so the
// pictures cannot differ from the program:
//
//	go run ./cmd/demo          makes them again if the program has changed
//	go run ./cmd/demo -force   always makes them
//	go run ./cmd/demo -check   only says whether they are up to date
//
// It needs Chrome, ffmpeg with SVT-AV1, and img2webp.
package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"time"
)

// stamp is the file that tells which program the pictures were made from.
const stamp = "made-from.txt"

func main() {
	out := flag.String("out", "docs/assets/demo", "folder for the pictures")
	force := flag.Bool("force", false, "make them even if they are up to date")
	check := flag.Bool("check", false, "only fail if they are not up to date")
	flag.Parse()
	log.SetFlags(0)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	err := run(ctx, ".", *out, *force, *check)
	cancel()
	stop()
	if err != nil {
		log.Fatal("demo: ", err)
	}
}

func run(ctx context.Context, root, out string, force, check bool) error {
	now, err := fingerprint(root)
	if err != nil {
		return err
	}
	made, err := os.ReadFile(filepath.Join(out, stamp))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	fresh := strings.TrimSpace(string(made)) == now
	switch {
	case check && !fresh:
		return errors.New("the pictures are older than the program. Run: go run ./cmd/demo")
	case fresh && !force:
		fmt.Println("The pictures are up to date.")
		return nil
	}
	if err := missing(); err != nil {
		return err
	}
	version, err := os.ReadFile(filepath.Join(root, "VERSION"))
	if err != nil {
		return err
	}
	work, err := os.MkdirTemp("", "discselector-demo-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(work) }()
	film, err := record(ctx, work, strings.TrimSpace(string(version)))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(out, 0o750); err != nil {
		return err
	}
	if err := film.encode(ctx, out); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, stamp), []byte(now+"\n"), 0o600)
}

// fingerprint changes with everything that can be seen in the pictures, and
// with the version, so that every release gets new ones.
func fingerprint(root string) (string, error) {
	h := sha256.New()
	for _, part := range []string{"VERSION", "cmd/demo", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, part), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || strings.HasPrefix(d.Name(), ".") || strings.Contains(d.Name(), "_test.") {
				return err
			}
			b, err := os.ReadFile(path) //nolint:gosec // our own source
			if err != nil {
				return err
			}
			name, err := filepath.Rel(root, path)
			fmt.Fprintf(h, "%s %d\n", filepath.ToSlash(name), len(b))
			h.Write(b)
			return err
		})
		if err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

// missing says which of the programs that are needed is not installed.
func missing() error {
	_, chrome := findChrome()
	_, ffmpeg := exec.LookPath("ffmpeg")
	_, webp := exec.LookPath("img2webp")
	return errors.Join(chrome, ffmpeg, webp)
}
