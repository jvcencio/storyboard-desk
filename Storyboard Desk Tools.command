#!/bin/sh
# Separate utility. A plain launch never opens a writable project.
set -eu
export PATH="${PATH:-/usr/bin:/bin:/usr/sbin:/sbin}:/opt/homebrew/bin:/usr/local/bin"
cd "$(dirname "$0")"
app=./build/lab/storyboard-lab
if [ ! -x "$app" ]; then
  go -C gosx-host run ./cmd/client
  go -C gosx-host build -trimpath -ldflags '-X main.labBuild=1' -o ../build/lab/storyboard-lab .
fi

choose_workspace() {
  /usr/bin/osascript -e 'POSIX path of (choose folder with prompt "Choose the Storyboard Desk data folder containing the projects")'
}
choose_archive() {
  /usr/bin/osascript -e 'POSIX path of (choose file of type {"zip"} with prompt "Choose a Storyboard Desk checkpoint ZIP")'
}
printf '%s\n' 'Storyboard Desk Tools' \
  '1    Inspect a workspace in read-only mode' \
  '2    Create a checkpoint of a closed workspace' \
  '3    Verify a checkpoint' \
  '4    Compare two checkpoints' \
  '5    Restore into a new folder' \
  '6    Try edits on a temporary copy of a checkpoint' \
  '7    Try edits on a copy of one saved project while the editor stays open' \
  '8    Verify an exported release ZIP' \
  '9    Compare a checkpoint with the current saved workspace' \
  '10   Recover missing or damaged media in a temporary project copy' \
  '11   Save one verified project ZIP while the editor stays open' \
  'Return to exit'
printf '> '
IFS= read -r choice
case "$choice" in
  1)
    workspace=$(choose_workspace) || exit 0
    exec "$app" -inspect -data-dir "$workspace"
    ;;
  2)
    printf '%s\n' 'Close the editor first. The ZIP includes all projects, media and provider receipts. Keep it private.'
    workspace=$(choose_workspace) || exit 0
    target=$(/usr/bin/osascript -e 'POSIX path of (choose file name with prompt "Choose a new ZIP outside the workspace" default name "Storyboard checkpoint.zip")') || exit 0
    exec "$app" -checkpoint "$target" -data-dir "$workspace"
    ;;
  3)
    source=$(choose_archive) || exit 0
    exec "$app" -verify-checkpoint "$source"
    ;;
  4)
    printf '%s\n' 'Select the earlier checkpoint, then the later checkpoint.'
    first=$(choose_archive) || exit 0
    second=$(choose_archive) || exit 0
    exec "$app" -compare-checkpoints "$first" "$second"
    ;;
  5)
    source=$(choose_archive) || exit 0
    target=$(/usr/bin/osascript -e 'POSIX path of (choose file name with prompt "Name a NEW folder for the restored workspace" default name "Restored Storyboard Desk")') || exit 0
    exec "$app" -restore-checkpoint "$source" -data-dir "$target"
    ;;
  6)
    source=$(choose_archive) || exit 0
    exec "$app" -lab-checkpoint "$source"
    ;;
  7)
    printf '%s\n' 'Choose your workspace, then choose a project by number here. Only its saved board and media are copied.'
    workspace=$(choose_workspace) || exit 0
    exec "$app" -lab-project :pick -data-dir "$workspace"
    ;;
  8)
    source=$(/usr/bin/osascript -e 'POSIX path of (choose file of type {"zip"} with prompt "Choose an exported Storyboard Desk release ZIP")') || exit 0
    exec "$app" -verify-release "$source"
    ;;
  9)
    printf '%s\n' 'Select the earlier checkpoint and then the workspace. Reading all files may take a while. You can leave the editor open.'
    source=$(choose_archive) || exit 0
    workspace=$(choose_workspace) || exit 0
    exec "$app" -compare-workspace "$source" -data-dir "$workspace"
    ;;
  10)
    printf '%s\n' 'Only exact matches for this project go into a new trial. No changes go back to your workspace.' \
      '1    Search this project’s media' '2    Also search a verified checkpoint ZIP' 'Return to cancel'
    printf '> '
    IFS= read -r scope
    case "$scope" in
      1) from=:local ;;
      2) from=$(choose_archive) || exit 0 ;;
      *) exit 0 ;;
    esac
    workspace=$(choose_workspace) || exit 0
    exec "$app" -lab-project :pick -data-dir "$workspace" -recover-media "$from"
    ;;
  11)
    printf '%s\n' 'Choose the data folder, a new ZIP outside it, then the project number here.' \
      'Includes one saved board, its media and exports. This ZIP is unencrypted. Keep it private.'
    workspace=$(choose_workspace) || exit 0
    target=$(/usr/bin/osascript -e 'POSIX path of (choose file name with prompt "Choose a new ZIP outside the workspace" default name "Storyboard project.zip")') || exit 0
    exec "$app" -checkpoint-project :pick -checkpoint "$target" -data-dir "$workspace"
    ;;
  "") exit 0 ;;
  *) printf '%s\n' 'Choose a number from 1 to 11.' >&2; exit 1 ;;
esac
