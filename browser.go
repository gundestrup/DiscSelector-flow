package main

import (
	"os"
	"path/filepath"
	"runtime"
)

// appWindow gives the command that opens url in a window of its own, without
// tabs or an address bar, with an installed Chrome, Edge or Brave. Other
// browsers cannot do that. exists and lookPath say what is installed.
func appWindow(goos, url string, exists func(string) bool, getenv func(string) string, lookPath func(string) (string, error)) (name string, args []string, ok bool) {
	arg := "--app=" + url
	switch goos {
	case "darwin":
		for _, app := range []string{"Google Chrome", "Microsoft Edge", "Brave Browser"} {
			for _, dir := range []string{"/Applications", filepath.Join(getenv("HOME"), "Applications")} {
				if at := filepath.Join(dir, app+".app"); exists(at) {
					return "open", []string{"-n", "-a", at, "--args", arg}, true
				}
			}
		}
	case "windows":
		for _, program := range []string{`Google\Chrome\Application\chrome.exe`, `Microsoft\Edge\Application\msedge.exe`, `BraveSoftware\Brave-Browser\Application\brave.exe`} {
			for _, v := range []string{"ProgramFiles", "ProgramFiles(x86)", "LocalAppData"} {
				if dir := getenv(v); dir != "" && exists(dir+`\`+program) {
					return dir + `\` + program, []string{arg}, true
				}
			}
		}
	default:
		for _, program := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "microsoft-edge", "brave-browser"} {
			if at, err := lookPath(program); err == nil {
				return at, []string{arg}, true
			}
		}
	}
	return "", nil, false
}

// normalTab gives the command that opens url in the usual browser.
func normalTab(goos, url string) (name string, args []string) {
	switch goos {
	case "darwin":
		return "open", []string{url}
	case "windows":
		return "rundll32", []string{"url.dll,FileProtocolHandler", url}
	}
	return "xdg-open", []string{url}
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// openBrowser shows url in an app window, or in the usual browser without one.
func openBrowser(url string) error {
	if name, args, ok := appWindow(runtime.GOOS, url, exists, os.Getenv, lookPath); ok {
		return start(name, args)
	}
	return openTab(url)
}

func openTab(url string) error {
	return start(normalTab(runtime.GOOS, url))
}
