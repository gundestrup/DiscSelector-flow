#!/bin/sh
# Runs all tests and says how much of the program they reach, by the Go tests
# and by the clicks in a real browser together. Fails when a function was never
# called. Needs Go, Node and Chrome.
set -eu
cd "$(dirname "$0")/.."
unit=coverage/go-unit click=coverage/go-click
rm -rf "$unit"
mkdir -p "$unit"
node --test e2e/click.test.mjs > coverage/click.txt 2>&1 &
clicks=$!
go test -cover -coverpkg=.,./internal/... . ./internal/... -args -test.gocoverdir="$PWD/$unit"
node --test internal/web/app_test.mjs
wait "$clicks" || { cat coverage/click.txt; exit 1; }
grep used: coverage/click.txt
go tool covdata textfmt -i="$unit,$click" -o coverage/go.txt
go tool cover -func=coverage/go.txt > coverage/functions.txt
tail -1 coverage/functions.txt
# The menu bar needs a Mac desktop and a person to click it.
if grep -v '/menubar/' coverage/functions.txt | grep -E '[^0-9]0\.0%$'; then
	echo "These functions were never called." >&2
	exit 1
fi
