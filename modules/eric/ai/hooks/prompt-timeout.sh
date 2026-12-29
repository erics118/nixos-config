#!/usr/bin/env bash
# deny an approval prompt or question box nobody answers in time, so the agent carries on instead of waiting
# claude shows the prompt while this waits, and an answer given first wins. a background subagent's is never shown
# claude's own askUserQuestionTimeout never fires in a session connected to remote control, so this covers questions too
# reads the PermissionRequest JSON on stdin. PROMPT_TIMEOUT sets the seconds
# this hook's timeout in claude/settings.json must stay longer, or claude stops the script before it can deny
wait=${PROMPT_TIMEOUT:-300}
tool=$(jq -r .tool_name)
sleep "$wait"
if [[ $tool == AskUserQuestion ]]; then
  m="Nobody answered this question within $wait seconds. Continue on your best judgment, and say which answer you assumed."
else
  m="Nobody answered this approval within $wait seconds, so it was cancelled. Do not retry it or do it another way. Carry on with the rest of the task, and list this step under Remaining."
fi
jq -n --arg m "$m" '{hookSpecificOutput:{hookEventName:"PermissionRequest",decision:{behavior:"deny",message:$m}}}'
