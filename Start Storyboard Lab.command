#!/bin/sh
set -eu
cd "$(dirname "$0")"
app=./build/lab/storyboard-lab
if [ ! -x "$app" ]; then
  go -C gosx-host run ./cmd/client
  go -C gosx-host build -trimpath -ldflags '-X main.labBuild=1' -o ../build/lab/storyboard-lab .
fi
exec "$app" -lab
