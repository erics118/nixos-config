#!/bin/sh
# run claude unattended on untrusted text and print its structured answer
# it can read DIR... and the current directory, edit modules/ here, and run COMMAND, with no web access
# usage: CLAUDE_CODE_OAUTH_TOKEN=... claude.sh PROMPT_FILE SCHEMA MAX_TURNS COMMAND [DIR...]
set -eu

[ -n "$CLAUDE_CODE_OAUTH_TOKEN" ] || {
  echo "the CLAUDE_CODE_OAUTH_TOKEN secret is missing" >&2
  exit 1
}
prompt=$(cat "$1")
schema=$2
turns=$3
command=$4
shift 4

# the version comes from the nixpkgs locked beside this script
root=$(cd -- "$(dirname -- "$0")/.." && pwd)
claude=$(NIXPKGS_ALLOW_UNFREE=1 nix build --impure --no-link --print-out-paths --inputs-from "$root" nixpkgs#claude-code)

# --restricted ignores the repo's own settings and keeps the file tools inside the listed directories
# the scrub keeps the token out of COMMAND's environment, and swaps dontAsk for the default mode
# with nobody to ask, both deny whatever --allowedTools doesn't list
export CLAUDE_CODE_SUBPROCESS_ENV_SCRUB=1 CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1
# a host build outlasts the default limit
export BASH_DEFAULT_TIMEOUT_MS=1800000 BASH_MAX_TIMEOUT_MS=1800000
answer=$("$claude/bin/claude" -p "$prompt" --restricted --no-session-persistence --model opus --max-turns "$turns" \
  --permission-mode dontAsk --tools Read,Grep,Glob,Edit,Write,Bash \
  --allowedTools "Edit(/modules/**)" "Bash($command *)" \
  --output-format json --json-schema "$schema" --add-dir "$@") || true

# everything claude writes ends up public, so a copy of the token there must stop the job
if { printf '%s\n' "$answer" && git add --all && git diff --cached; } | grep -qF "$CLAUDE_CODE_OAUTH_TOKEN"; then
  echo "the token is in claude's output" >&2
  exit 1
fi
# with verbose on in claude's config, the answer is a list of messages that ends in the result
printf '%s\n' "$answer" | jq -e '[.] | flatten | last
  | if .is_error then error("claude failed: \(.subtype) \(.api_error_status)") else .structured_output end'
