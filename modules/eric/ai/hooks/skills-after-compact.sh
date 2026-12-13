#!/usr/bin/env bash
# after compaction, name the skills the session loaded, so the agent loads them again
# the summary keeps few of a skill's rules, and the harness restores only some skill texts
# usage: skills-after-compact.sh, with transcript_path and cwd in the JSON on stdin
# always exit 0, so a failure never blocks the agent
input=$(cat)
transcript=$(jq -r '.transcript_path // empty' <<<"$input" 2>/dev/null)
cwd=$(jq -r '.cwd // empty' <<<"$input" 2>/dev/null)
[[ -n $transcript && -r $transcript ]] || exit 0
# a skill loads through a Skill tool call, or through a slash command the user typed.
# a slash command counts only when a global or project skill by that name exists, which drops /model and the like
# -R with fromjson? skips a malformed line, where a plain jq stream stops at it
skills=$(jq -rR 'fromjson? |
  if .type == "assistant" then .message.content[]? | select(.type == "tool_use" and .name == "Skill") | .input.skill // empty
  elif .type == "user" and (.message.content | type) == "string" then
    .message.content | capture("<command-name>/(?<n>[^<]+)</command-name>")?.n // empty | "/" + .
  else empty end' -- "$transcript" 2>/dev/null |
  while IFS= read -r s; do
    if [[ $s != /* ]]; then
      printf '%s\n' "$s"
    elif [[ -f $HOME/.claude/skills/${s#/}/SKILL.md || (-n $cwd && -f $cwd/.claude/skills/${s#/}/SKILL.md) ]]; then
      printf '%s\n' "${s#/}"
    fi
  done | awk '!seen[$0]++' | paste -sd, - | sed 's/,/, /g')
[[ -n $skills ]] || exit 0
msg="This session was just compacted. Skills it loaded before compaction: $skills. The summary keeps few of their rules. Before the next reply that does a task one of these covers, load that skill again with the Skill tool, unless its full text is already in your context. Do not rerun a skill's one-time setup."
jq -n --arg c "$msg" '{hookSpecificOutput:{hookEventName:"SessionStart",additionalContext:$c}}'
exit 0
