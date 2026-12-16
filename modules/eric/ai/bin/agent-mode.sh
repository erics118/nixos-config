#!/usr/bin/env bash
# set or print this claude session's mode, which hooks/agent-mode.sh and the statusline read
# a session with no mode of its own takes its repo's, autonomous where git config eric-agent.autonomous is on
# usage: agent-mode.sh [on|off], with CLAUDE_CODE_SESSION_ID set, run in the session's directory
set -euo pipefail
id=${CLAUDE_CODE_SESSION_ID:?not in a claude session}
dir=${XDG_STATE_HOME:-$HOME/.local/state}/agent-mode
mkdir -p "$dir"
case ${1:-} in
on) echo autonomous >"$dir/$id" ;;
off) echo manual >"$dir/$id" ;;
'') ;;
*)
  echo 'usage: agent-mode.sh [on|off]' >&2
  exit 2
  ;;
esac
if [[ -r $dir/$id ]]; then
  cat "$dir/$id"
elif [[ $(git config --get eric-agent.autonomous 2>/dev/null) == on ]]; then
  echo autonomous
else
  echo manual
fi
