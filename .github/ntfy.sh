#!/bin/sh
# send a phone alert that opens URL when tapped
# usage: NTFY_TOKEN=... ntfy.sh TITLE MESSAGE URL
set -eu

# the token goes in through a config on stdin, so it never shows in curl's arguments
printf 'header = "Authorization: Bearer %s"\n' "$NTFY_TOKEN" |
  curl -sS --fail --retry 3 --retry-all-errors -o /dev/null --config - https://ntfy.eriz.cc \
    --data-raw "$(jq -nc --arg title "$1" --arg message "$2" --arg click "$3" \
      '{ topic: "claude", $title, $message, $click, tags: ["nix"] }')"
