package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

func findChrome() (string, error) {
	for _, p := range []string{
		os.Getenv("CHROME"),
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", "/Applications/Chromium.app/Contents/MacOS/Chromium",
		"/usr/bin/google-chrome", "/usr/bin/google-chrome-stable", "/usr/bin/chromium", "/usr/bin/chromium-browser",
	} {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() { //nolint:gosec // CHROME is the user's choice
			return p, nil
		}
	}
	return "", errors.New("Chrome is not installed. Set CHROME to its program file") //nolint:staticcheck // a name
}

// chrome is one tab of a browser without a window, driven over the DevTools
// protocol. It has a profile of its own and can reach this computer only.
type chrome struct {
	cmd     *exec.Cmd
	out     io.WriteCloser
	in      *bufio.Reader
	last    int
	session string
}

func startChrome(ctx context.Context, work string) (*chrome, error) {
	program, err := findChrome()
	if err != nil {
		return nil, err
	}
	args := []string{
		"--headless=new", "--remote-debugging-pipe", "--user-data-dir=" + filepath.Join(work, "chrome"), "--no-first-run", "--no-default-browser-check",
		"--disable-sync", "--disable-extensions", "--disable-background-networking", "--disable-component-update", "--hide-scrollbars",
		"--force-color-profile=srgb", "--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1", "about:blank",
	}
	if os.Getenv("CI") != "" {
		args = append([]string{"--no-sandbox"}, args...)
	}
	theirIn, out, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	in, theirOut, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	// nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command -- Chrome from CHROME or a fixed path
	c := &chrome{cmd: exec.CommandContext(ctx, program, args...), out: out, in: bufio.NewReader(in)}
	c.cmd.ExtraFiles = []*os.File{theirIn, theirOut} // 3 and 4, as Chrome expects
	err = c.cmd.Start()
	theirIn.Close()
	theirOut.Close()
	return c, err
}

func (c *chrome) close() {
	c.session = ""
	_ = c.send("Browser.close", nil, nil)
	c.out.Close()
	_ = c.cmd.Wait()
}

// send asks Chrome for something and waits for the answer.
func (c *chrome) send(method string, params map[string]any, answer any) error {
	c.last++
	ask := map[string]any{"id": c.last, "method": method, "params": params}
	if params == nil {
		delete(ask, "params")
	}
	if c.session != "" {
		ask["sessionId"] = c.session
	}
	b, err := json.Marshal(ask)
	if err != nil {
		return err
	}
	if _, err := c.out.Write(append(b, 0)); err != nil {
		return fmt.Errorf("%s: %w", method, err)
	}
	for {
		b, err := c.in.ReadBytes(0)
		if err != nil {
			return fmt.Errorf("%s: %w", method, err)
		}
		var m struct {
			ID     int
			Result json.RawMessage
			Error  *struct{ Message string }
		}
		if err := json.Unmarshal(b[:len(b)-1], &m); err != nil {
			return err
		}
		switch {
		case m.ID != c.last: // an event
		case m.Error != nil:
			return fmt.Errorf("%s: %s", method, m.Error.Message)
		case answer == nil:
			return nil
		default:
			return json.Unmarshal(m.Result, answer)
		}
	}
}

// tab opens a new tab and goes on there.
func (c *chrome) tab(url string, w, h int, scale float64) error {
	c.session = ""
	var t struct{ TargetID, SessionID string }
	if err := c.send("Target.createTarget", map[string]any{"url": url}, &t); err != nil {
		return err
	}
	if err := c.send("Target.attachToTarget", map[string]any{"targetId": t.TargetID, "flatten": true}, &t); err != nil {
		return err
	}
	c.session = t.SessionID
	err := c.send("Emulation.setDeviceMetricsOverride", map[string]any{"width": w, "height": h, "deviceScaleFactor": scale, "mobile": false}, nil)
	return errors.Join(err, c.dark(false), c.until(`document.readyState === "complete"`))
}

func (c *chrome) dark(on bool) error {
	value := "light"
	if on {
		value = "dark"
	}
	return c.send("Emulation.setEmulatedMedia", map[string]any{"features": []map[string]string{{"name": "prefers-color-scheme", "value": value}}}, nil)
}

// eval runs code in the page.
func (c *chrome) eval(code string, answer any) error {
	var r struct {
		Result           struct{ Value json.RawMessage }
		ExceptionDetails *struct {
			Text      string
			Exception struct{ Description string }
		}
	}
	err := c.send("Runtime.evaluate", map[string]any{"expression": code, "awaitPromise": true, "returnByValue": true, "userGesture": true}, &r)
	if err != nil {
		return err
	}
	if e := r.ExceptionDetails; e != nil {
		return fmt.Errorf("%s %s in %s", e.Text, e.Exception.Description, code)
	}
	if answer == nil || r.Result.Value == nil {
		return nil
	}
	return json.Unmarshal(r.Result.Value, answer)
}

func (c *chrome) until(code string) error {
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(30 * time.Millisecond) {
		var ok bool
		err := c.eval("!!("+code+")", &ok)
		if ok || time.Now().After(end) {
			if !ok {
				return errors.Join(fmt.Errorf("waited in vain for %s", code), err)
			}
			return nil
		}
	}
}

func (c *chrome) mouse(x, y float64) error {
	for _, t := range []string{"mouseMoved", "mousePressed", "mouseReleased"} {
		p := map[string]any{"type": t, "x": x, "y": y, "button": "left", "clickCount": 1}
		if err := c.send("Input.dispatchMouseEvent", p, nil); err != nil {
			return err
		}
	}
	return nil
}

func (c *chrome) shot() ([]byte, error) {
	var r struct{ Data string }
	if err := c.send("Page.captureScreenshot", map[string]any{"format": "png"}, &r); err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(r.Data)
}

// upload puts a file in a file field.
func (c *chrome) upload(css, file string) error {
	var doc struct{ Root struct{ NodeID int } }
	if err := c.send("DOM.getDocument", nil, &doc); err != nil {
		return err
	}
	var node struct{ NodeID int }
	if err := c.send("DOM.querySelector", map[string]any{"nodeId": doc.Root.NodeID, "selector": css}, &node); err != nil {
		return err
	}
	return c.send("DOM.setFileInputFiles", map[string]any{"nodeId": node.NodeID, "files": []string{file}}, nil)
}
