#!/usr/bin/env bash
# print a running Claude session's state and its last message, from its transcript
# usage: chat-state.sh NAME [LINES]
set -euo pipefail
[ $# -ge 1 ] || {
  echo "usage: chat-state.sh NAME [LINES]" >&2
  exit 2
}
name=$1
max=${2:-20}

rows=$(claude agents --json | jq -r --arg n "$name" '.[] | select(.name == $n) | [.status, .sessionId, .cwd] | @tsv')
[ -n "$rows" ] || {
  echo "no running session is named '$name'" >&2
  exit 1
}
[ "$(wc -l <<<"$rows")" -eq 1 ] || {
  printf "more than one session is named '%s':\n%s\n" "$name" "$rows" >&2
  exit 1
}
IFS=$'\t' read -r status id cwd <<<"$rows"

files=("$HOME"/.claude/projects/*/"$id.jsonl")
[ -e "${files[0]}" ] || {
  echo "$name is $status, but has no transcript yet" >&2
  exit 1
}
printf 'state: %s\ncwd: %s\ntranscript: %s\n\n' "$status" "$cwd" "${files[0]}"

# fromjson? skips a line the session is still writing
message=$(
  jq -Rc 'fromjson? | select(.type == "assistant" and .isSidechain != true)
    | [.message.content[] | select(.type == "text").text] | select(length > 0) | join("\n")' "${files[0]}" |
    tail -n 1 | jq -r .
)
total=$(wc -l <<<"$message")
head -n "$max" <<<"$message"
[ "$total" -le "$max" ] || printf '(first %s of %s lines, pass a larger LINES for the rest)\n' "$max" "$total"
