#!/bin/bash
set +x
set -euo pipefail
export LC_ALL=C

printf 'Paste your OpenAI project API key and press Return (input is hidden): ' >&2
IFS= read -r -s openai_key
printf '\n' >&2
if [[ -z "$openai_key" || "$openai_key" == *[[:space:]]* ]]; then
  echo 'Paste the full key on one line.' >&2
  exit 1
fi

# The built-in security password prompt truncates at 128 bytes. Feed one
# hex-encoded command through a pipe, keeping the key out of process arguments.
prefix='add-generic-password -U -a StoryboardDesk -s "Storyboard Desk OpenAI" -X '
# security reads commands into a 4096-byte buffer, including the line ending.
if (( ${#prefix} + 2 * ${#openai_key} + 2 > 4096 )); then
  echo 'This key exceeds the Keychain command input limit.' >&2
  exit 1
fi
encoded_key=$(builtin printf '%s' "$openai_key" | /usr/bin/od -An -v -tx1 | /usr/bin/tr -d '[:space:]')
if ! builtin printf '%s%s\n' "$prefix" "$encoded_key" | /usr/bin/security -iq >/dev/null 2>&1; then
  echo 'Keychain could not save the OpenAI key.' >&2
  exit 1
fi
unset encoded_key
saved_key=$(/usr/bin/security find-generic-password -a StoryboardDesk -s 'Storyboard Desk OpenAI' -w)
if [[ "$saved_key" != "$openai_key" ]]; then
  echo 'Keychain did not return the complete key.' >&2
  exit 1
fi
unset saved_key openai_key
echo 'Key saved in your Mac keychain. In Song planning, select OpenAI and choose Check OpenAI connection.'
