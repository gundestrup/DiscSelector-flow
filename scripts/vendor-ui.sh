#!/bin/sh
# Copy the pinned npm files into the embedded static folder. They are committed;
# the app never loads anything from a CDN.
set -eu
cd "$(dirname "$0")/.."
dst=internal/web/static/vendor
mkdir -p "$dst"
cp node_modules/bulma/css/bulma.min.css "$dst/bulma.min.css"
cp node_modules/@alpinejs/csp/dist/cdn.min.js "$dst/alpine-csp.min.js"
echo "vendored: bulma + alpine-csp -> $dst"
