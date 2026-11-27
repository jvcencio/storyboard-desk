#!/bin/sh
set -eu
echo 'Storyboard Desk · fal'
echo 'Paste your fal API key at the hidden password prompt and press Return.'
echo 'If asked to verify, paste the same key and press Return again.'
/usr/bin/security add-generic-password -U -a StoryboardDesk -s 'Storyboard Desk fal' -w
echo 'Saved to your Mac login Keychain. In Generate, choose Check fal connection.'
