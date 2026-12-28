package main

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestAppWindow(t *testing.T) {
	const url = "http://127.0.0.1:1"
	env := func(v string) string { return map[string]string{"HOME": "/h", "LocalAppData": `C:\l`}[v] }
	none := func(string) bool { return false }
	missing := func(string) (string, error) { return "", errors.New("not there") }
	for _, goos := range []string{"darwin", "windows", "linux"} {
		if name, _, ok := appWindow(goos, url, none, env, missing); ok {
			t.Errorf("%s without a browser: %s", goos, name)
		}
	}
	edge := func(path string) bool { return strings.Contains(path, "Edge") }
	for goos, want := range map[string]string{"darwin": "open", "windows": `C:\l\Microsoft\Edge\Application\msedge.exe`, "linux": "/usr/bin/chromium"} {
		name, args, ok := appWindow(goos, url, edge, env, func(p string) (string, error) {
			if p != "chromium" {
				return "", errors.New("not there")
			}
			return "/usr/bin/" + p, nil
		})
		if !ok || name != want || !slices.Contains(args, "--app="+url) {
			t.Errorf("%s: %s %v %v", goos, name, args, ok)
		}
	}
	for goos, want := range map[string]string{"darwin": "open", "windows": "rundll32", "linux": "xdg-open"} {
		if name, args := normalTab(goos, url); name != want || args[len(args)-1] != url {
			t.Errorf("tab on %s: %s %v", goos, name, args)
		}
	}
	if exists("/no/such/file") {
		t.Error("found what is not there")
	}
}
