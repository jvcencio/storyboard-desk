#!/bin/sh
set -eu
cd "$(dirname "$0")"
app='./build/gosx/storyboard-desk-go'
if [ ! -x "$app" ]; then
  go -C gosx-host run ./cmd/package
fi
exec "$app" -browser -song-planning -port 58128 -data-dir "$HOME/Library/Application Support/Storyboard Desk Christmas Pilot" -init-data-dir
