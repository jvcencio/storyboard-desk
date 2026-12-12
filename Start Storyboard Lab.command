#!/bin/sh
set -eu
export PATH="${PATH:-/usr/bin:/bin:/usr/sbin:/sbin}:/opt/homebrew/bin:/usr/local/bin"
case "$#:${1:-}" in
  0:|1:-no-open) ;;
  *) printf '%s\n' 'Use Start Storyboard Lab.command with no arguments or -no-open.' >&2; exit 2 ;;
esac
cd "$(dirname "$0")"
app=./build/lab/storyboard-lab
if [ ! -x "$app" ]; then
  go -C gosx-host run ./cmd/client
  go -C gosx-host build -trimpath -ldflags '-X main.labBuild=1' -o ../build/lab/storyboard-lab .
fi
exec "$app" -lab "$@"
