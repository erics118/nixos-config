#!/usr/bin/env bash
# deny an approval prompt nobody answers in time, so the agent carries on instead of waiting
# claude shows the prompt while this waits, and an answer given first wins. a background subagent's is never shown
# reads the PermissionRequest JSON on stdin. PROMPT_TIMEOUT sets the seconds
wait=${PROMPT_TIMEOUT:-60}
# claude's question box has its own timer, askUserQuestionTimeout in settings.json
[[ $(jq -r .tool_name) == AskUserQuestion ]] && exit 0
sleep "$wait"
jq -n --arg m "Nobody answered this approval within $wait seconds, so it was cancelled. Do not retry it or do it another way. Carry on with the rest of the task, and list this step under Remaining." \
  '{hookSpecificOutput:{hookEventName:"PermissionRequest",decision:{behavior:"deny",message:$m}}}'
