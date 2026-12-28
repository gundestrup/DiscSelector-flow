---
name: desktop-builds
description: Use when changing build.sh, the Mac app or DMG, the menu bar icon, signing, the program icons, how the browser window is opened or when the program quits.
---

# Desktop builds

| Part | Where |
| --- | --- |
| All downloads, into `dist/` | `build.sh` |
| Mac app, run with a menu | `app.go`, `menubar/`, `packaging/macos/` |
| Opening the page | `browser.go` |
| Quit when the last page is closed | `internal/web/pages.go` |
| Icons | `scripts/draw-icons.sh`, `cmd/icons` |

- macOS: a signed `.app` in a `.dmg`, built on a Mac only. It needs cgo for the
  menu bar and `MACOSX_DEPLOYMENT_TARGET`, or it runs on the newest macOS only.
- The signature is ad hoc, so a downloaded copy needs *Open Anyway* once. Signing
  with a Developer ID and notarizing are not set up.
- Everything else builds with `CGO_ENABLED=0`. A `.m` file needs a
  `//go:build darwin && cgo` line, or other builds fail.
- Windows gets its icon from `rsrc_windows_*.syso`, made with `AppIcon.icns` by
  `scripts/draw-icons.sh` after the logo changed. Both are committed. Linux
  programs carry no icon.
- The app window is Chrome, Edge or Brave with `--app=`; `-tab` uses the usual
  browser.

## Check

Try the built app from the DMG, with its own home folder and port, so that a copy
that runs and its catalog are left alone:

```bash
open -n --env HOME=/tmp/trial /path/to/DiscSelector.app --args -addr 127.0.0.1:8799
```

A new way to stop must let running requests finish: end the context given to `run`,
never the process.

The tests cannot see the menu bar icon or a real browser window: look at them.
