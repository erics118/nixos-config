#!/usr/bin/env bash
# on each prompt in autonomous mode, give the agent the mode and its rules, so neither depends on memory
# bin/agent-mode.sh decides the mode. manual mode adds nothing
# usage: agent-mode.sh, with session_id and cwd in the JSON on stdin
# always exit 0, so a failure never blocks the prompt
ai=$(dirname "$(realpath "$0")")/..
input=$(cat)
id=$(jq -r '.session_id // empty' <<<"$input" 2>/dev/null)
cwd=$(jq -r '.cwd // empty' <<<"$input" 2>/dev/null)
mode=$(cd -- "${cwd:-.}" 2>/dev/null && CLAUDE_CODE_SESSION_ID=$id "$ai/bin/agent-mode.sh" 2>/dev/null)
[[ $mode == autonomous ]] || exit 0
rules=$(cat "$ai/skills/claude/autonomous/rules.md" 2>/dev/null)
jq -n --arg c "Mode: autonomous. Follow these rules until a prompt arrives without this line.
${rules:-The autonomous rules file is missing, so say so and work in manual mode.}" \
  '{hookSpecificOutput:{hookEventName:"UserPromptSubmit",additionalContext:$c}}'
exit 0
