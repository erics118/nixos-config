#!/bin/sh
# run claude unattended on untrusted text and print its structured answer
# it gets file tools only: it reads this directory and DIR..., and edits modules/ here
# no tool runs a command or opens a url, so nothing it reads can start a process that sees the token
# usage: CLAUDE_CODE_OAUTH_TOKEN=... claude.sh PROMPT_FILE SCHEMA MAX_TURNS DIR...
set -eu

[ -n "$CLAUDE_CODE_OAUTH_TOKEN" ] || {
  echo "the CLAUDE_CODE_OAUTH_TOKEN secret is missing" >&2
  exit 1
}
prompt=$(cat "$1")
schema=$2
turns=$3
shift 3

# the version comes from the nixpkgs locked beside this script
root=$(cd -- "$(dirname -- "$0")/.." && pwd)
claude=$(NIXPKGS_ALLOW_UNFREE=1 nix build --impure --no-link --print-out-paths --inputs-from "$root" nixpkgs#claude-code)

# --restricted ignores the repo's own settings and refuses files outside the directories, even through a symlink
# the scrub keeps the token from the search program that Grep starts
export CLAUDE_CODE_SUBPROCESS_ENV_SCRUB=1 CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1
answer=$("$claude/bin/claude" -p "$prompt

Besides the current directory, you can read: $*" \
  --restricted --no-session-persistence --model opus --max-turns "$turns" \
  --permission-mode dontAsk --tools Read,Grep,Glob,Edit,Write --allowedTools "Edit(/modules/**)" \
  --output-format json --json-schema "$schema" --add-dir "$@") || true

# with verbose on in claude's config, the answer is a list of messages that ends in the result
printf '%s\n' "$answer" | jq -e '[.] | flatten | last
  | if .is_error then error("claude failed: \(.subtype) \(.api_error_status)") else .structured_output end'
