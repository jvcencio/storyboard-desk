#!/bin/sh
set -eu
echo 'Paste your OpenAI project API key at the hidden password prompt.'
echo 'Press Return and confirm the same key if prompted again.'
/usr/bin/security add-generic-password -U -a StoryboardDesk -s 'Storyboard Desk OpenAI' -w
echo 'Key saved in your Mac keychain. In Song planning, select OpenAI and choose Check OpenAI connection.'
