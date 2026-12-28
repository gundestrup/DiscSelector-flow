#!/bin/sh
# Collects the licence of the program and of everything inside it in one text
# file, which the program shows under Help, so that every copy carries them. Run
# it after changing go.mod, package.json or LICENSE
# (needs "npm ci"). Only files already on this computer are read.
set -eu
cd "$(dirname "$0")/.."
out=internal/web/static/notices.txt
section() { printf '\n\n==== %s ====\n\n' "$1"; }
mit() {
  cat <<'M'
Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
M
}
{
  cat <<'M'
DiscSelector, a catalog and titlesheet printer for Discgear storage units
Copyright (C) 2026 Svend Gundestrup
https://github.com/gundestrup/DiscSelector-flow

This program is free software: you can redistribute it and/or modify it under
the terms of the GNU Affero General Public License as published by the Free
Software Foundation, either version 3 of the License, or (at your option) any
later version. It is distributed WITHOUT ANY WARRANTY; without even the implied
warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.

It contains the software below. Thanks to everyone who made it. The logo of TMDB
belongs to TMDB. The name of the program is drawn with the fonts Expanse, by
Alfareaniy, and Protomolecule, by Brian J. Hall, which are free for personal and
non-commercial use only, and Orbitron. Discgear and the names of its products belong to their owner.
The licence of DiscSelector itself is at the end.
M
  section "Bulma $(node -p 'require("./node_modules/bulma/package.json").version'), https://bulma.io"
  cat node_modules/bulma/LICENSE
  section "Alpine.js $(node -p 'require("./node_modules/@alpinejs/csp/package.json").version'), https://alpinejs.dev"
  printf 'MIT License\n\nCopyright © 2019-2025 Caleb Porzio and contributors\n\n' # the package has no licence file
  mit
  section "Vue reactivity, part of Alpine.js, https://vuejs.org"
  cat node_modules/@vue/reactivity/LICENSE
  section "Go standard library and golang.org/x, https://go.dev"
  cat "$(go list -m -f '{{.Dir}}' golang.org/x/text)/LICENSE"
  for os in darwin linux windows; do
    GOOS=$os go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' .
  done | sort -u | while read -r path version dir; do
    case $path in golang.org/x/*) continue ;; esac
    for f in "$dir"/LICENSE*; do
      [ "$(basename "$f")" = LICENSE-LOGO ] && continue # no logo is used
      section "$path $version, $(basename "$f")"
      cat "$f"
    done
  done
  section "DiscSelector, LICENSE"
  cat LICENSE
} > "$out"
echo "wrote $out"
