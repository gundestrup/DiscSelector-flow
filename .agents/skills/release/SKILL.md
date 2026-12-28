---
name: release
description: Use when preparing or publishing a version - VERSION, CHANGELOG.md, the demo pictures, the release workflow or a v* tag.
---

# Release

Only when asked to. *Release* in the README is canonical.

1. Put the number in `VERSION`, a heading `## [x.y.z] - YYYY-MM-DD` in
   `CHANGELOG.md`, and change the version badge in the README.
2. `./scripts/release-notes.sh` says whether the first two agree.
3. `go run ./cmd/demo -force` makes the pictures. It needs Chrome, `img2webp` and
   `ffmpeg` with SVT-AV1. `go run ./cmd/demo -check` must pass.
4. Commit, wait for CI, then push the tag `vx.y.z`.

The workflow tests on Linux, builds the programs on a Mac (the app has to be
signed there) and publishes them with checksums and the CHANGELOG text.

Any change to the program makes the pictures out of date.
