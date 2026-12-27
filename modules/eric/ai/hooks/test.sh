#!/usr/bin/env bash
# shellcheck disable=SC2016
set -euo pipefail

hooks=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$hooks/../../../../" && pwd)
settings="$root/modules/eric/ai/claude/settings.json"
repo=$(mktemp -d)
trap 'rm -rf "$repo"' EXIT

# the harnesses run agent-guard from PATH, so build the working tree's copy first
(cd "$hooks/../guard" && go build -o "$repo/guard-bin/agent-guard" .)
PATH=$repo/guard-bin:$PATH

# the hook scripts' own behavior. whether the config files agree is ai/consistency.sh, which checks.nix runs
tested=()
skipped=()

expect_quiet() {
  local name=$1 script=$2 input=$3 output
  tested+=("$script")
  output=$(cd "$repo" && printf '%s' "$input" | "$hooks/$script")
  [ -z "$output" ] || {
    printf 'FAIL %s: %s\n' "$name" "$output"
    exit 1
  }
  printf 'ok %s\n' "$name"
}

# agent-guard runs the checks, whose cases are the go tests in guard/.
# that a missing agent-guard blocks is ai/consistency.sh's, since the hook commands do it
jq -cn --arg cwd "$repo" '{cwd:$cwd,tool_input:{command:"rm f"}}' | agent-guard pre claude block-rm | jq -e '.hookSpecificOutput.permissionDecision == "deny"' >/dev/null || {
  printf 'FAIL agent-guard did not run a check\n'
  exit 1
}
printf 'ok guard runs a check\n'

# a stub tmux names a plain file as the pane's tty, so the test never rings a real bell
# it shows the pane in window @1, lists $TMUX_CLIENTS as the clients, and logs each set to tmux-set
mkdir "$repo/tmux-bin"
cat >"$repo/tmux-bin/tmux" <<EOF
#!/bin/sh
case "\$1" in
list-clients) printf '%s\n' "\$TMUX_CLIENTS" ;;
set) echo "\$*" >>"$repo/tmux-set" ;;
display)
  case "\$*" in
  *pane_tty*) echo "$repo/pane-tty" ;;
  *window_id*) echo @1 ;;
  esac
  ;;
esac
EOF
chmod +x "$repo/tmux-bin/tmux"
: >"$repo/pane-tty"
TMUX_PANE='' expect_quiet tmux-bell-outside-tmux tmux-bell.sh '{}'
[ ! -s "$repo/pane-tty" ] || {
  printf 'FAIL tmux-bell rang outside tmux\n'
  exit 1
}
TMUX_CLIENTS=$'attached @1\nattached,focused @2' PATH=$repo/tmux-bin:$PATH TMUX_PANE=%1 expect_quiet tmux-bell tmux-bell.sh '{}'
[ "$(cat "$repo/pane-tty")" = $'\a' ] || {
  printf 'FAIL tmux-bell did not ring the pane tty\n'
  exit 1
}
grep -qx 'set -w -t %1 @bell 1' "$repo/tmux-set" || {
  printf 'FAIL tmux-bell did not set @bell on a window no focused client shows\n'
  exit 1
}
printf 'ok tmux-bell-mark\n'
rm "$repo/tmux-set"
TMUX_CLIENTS='focused @1' PATH=$repo/tmux-bin:$PATH TMUX_PANE=%1 expect_quiet tmux-bell-seen tmux-bell.sh '{}'
[ ! -e "$repo/tmux-set" ] || {
  printf 'FAIL tmux-bell set @bell on a window a focused client shows: %s\n' "$(cat "$repo/tmux-set")"
  exit 1
}

# a private tmux server, with timeout standing in for an agent the pane's shell starts
if command -v tmux >/dev/null; then
  tested+=(tmux-agent-resume.sh)
  # the agent's prefix, so a server a failed run leaks is the agent's to kill
  sock=eric-agent-scratch-agent-resume-test-$$
  resume_tmux() { tmux -L "$sock" -f /dev/null "$@"; }
  run_hook="'$hooks/tmux-agent-resume.sh' claude <<<'{\"session_id\":\"abc\"}'"
  # each pane signals once its hook has run, then stays open so its options can be read.
  # tmux runs a command given as several arguments without a shell, so $SHELL never matters
  resume_tmux new -d -s direct bash -c "timeout 5 $run_hook; tmux wait-for -S direct; sleep 5"
  resume_tmux new -d -s nested bash -c "timeout 5 timeout 5 $run_hook; tmux wait-for -S nested; sleep 5"
  # the agent is the pane's own process, as in an agent-side split
  resume_tmux new -d -s side timeout 5 bash -c "$run_hook; tmux wait-for -S side; sleep 5"
  # the pane's timeout 5 ends a stuck hook, so a pane that has not signaled by now never will
  for pane in direct nested side; do
    timeout 20 tmux -L "$sock" -f /dev/null wait-for "$pane" || {
      resume_tmux kill-server 2>/dev/null || true
      printf 'FAIL tmux-agent-resume: pane %s never signaled\n' "$pane"
      exit 1
    }
  done
  top=$(resume_tmux show -pqv -t =direct: @agent_resume)
  nested=$(resume_tmux show -pqv -t =nested: @agent_resume)
  side=$(resume_tmux show -pqv -t =side: @agent_resume)
  resume_tmux kill-server
  [ "$top" = 'claude --resume abc' ] || {
    printf 'FAIL tmux-agent-resume recorded %q\n' "$top"
    exit 1
  }
  printf 'ok tmux-agent-resume\n'
  [ -z "$nested" ] || {
    printf 'FAIL tmux-agent-resume recorded a nested agent: %q\n' "$nested"
    exit 1
  }
  printf 'ok tmux-agent-resume-nested\n'
  [ "$side" = 'claude --resume abc' ] || {
    printf 'FAIL tmux-agent-resume recorded %q for an agent-side pane\n' "$side"
    exit 1
  }
  printf 'ok tmux-agent-resume-side\n'
else
  skipped+=(tmux-agent-resume.sh)
  printf 'skip tmux-agent-resume: tmux is not on PATH\n'
fi

tested+=(reminders.sh)
rem_home=$repo/reminders-home
rem_repo=$repo/reminders-repo
mkdir -p "$rem_home/.eric"
git init -q "$rem_repo"
HOME=$rem_home expect_quiet reminders-empty reminders.sh '{}'
printf -- '- global item\n' >"$rem_home/.eric/reminders.md"
mkdir "$rem_repo/.eric"
printf -- '- repo item\n' >"$rem_repo/.eric/reminders.md"
# a worktree reads its main repo's list
git -C "$rem_repo" worktree add -q "$repo/reminders-wt"
HOME=$rem_home "$hooks/reminders.sh" <<<"{\"cwd\":\"$repo/reminders-wt\"}" |
  jq -e --arg f "$rem_repo/.eric/reminders.md" '.hookSpecificOutput.additionalContext | contains("- global item") and contains("- repo item") and contains($f)' >/dev/null || {
    printf 'FAIL reminders did not show both lists from a worktree\n'
    exit 1
  }
printf 'ok reminders-both\n'

# skills-after-compact.sh names each skill the transcript loaded, once, and stays quiet without one
tested+=(skills-after-compact.sh)
sac=$repo/sac.jsonl
skill_use() { jq -cn --arg s "$1" '{type:"assistant",message:{content:[{type:"tool_use",name:"Skill",input:{skill:$s}}]}}'; }
{
  skill_use studying
  skill_use tex-math
  skill_use studying
} >"$sac"
"$hooks/skills-after-compact.sh" <<<"{\"transcript_path\":\"$sac\"}" |
  jq -e '.hookSpecificOutput.additionalContext | contains("studying, tex-math") and (test("studying.*studying") | not)' >/dev/null || {
    printf 'FAIL skills-after-compact did not name each loaded skill once\n'
    exit 1
  }
printf 'ok skills-after-compact-named\n'
# a slash command counts as a skill load only when a skill by that name exists
slash() { jq -cn --arg c "<command-name>/$1</command-name>" '{type:"user",message:{content:$c}}'; }
mkdir -p "$repo/sac-home/.claude/skills/audit"
: >"$repo/sac-home/.claude/skills/audit/SKILL.md"
{
  slash model
  slash audit
  skill_use audit
} >"$sac"
HOME=$repo/sac-home "$hooks/skills-after-compact.sh" <<<"{\"transcript_path\":\"$sac\"}" |
  jq -e '.hookSpecificOutput.additionalContext | contains("loaded before compaction: audit.")' >/dev/null || {
    printf 'FAIL skills-after-compact did not name a slash-command skill, once, without other commands\n'
    exit 1
  }
printf 'ok skills-after-compact-slash\n'
# a project skill under the session's cwd counts too
mkdir -p "$repo/sac-proj/.claude/skills/deploy"
: >"$repo/sac-proj/.claude/skills/deploy/SKILL.md"
slash deploy >"$sac"
HOME=$repo/sac-home "$hooks/skills-after-compact.sh" <<<"{\"transcript_path\":\"$sac\",\"cwd\":\"$repo/sac-proj\"}" |
  jq -e '.hookSpecificOutput.additionalContext | contains("loaded before compaction: deploy.")' >/dev/null || {
    printf 'FAIL skills-after-compact did not name a project skill started by slash command\n'
    exit 1
  }
printf 'ok skills-after-compact-project\n'
# a malformed line, such as one cut short by a crash, skips only that line
{
  skill_use studying
  printf '{"type":"assistant","message":{"con\n'
  skill_use tex-math
} >"$sac"
"$hooks/skills-after-compact.sh" <<<"{\"transcript_path\":\"$sac\"}" |
  jq -e '.hookSpecificOutput.additionalContext | contains("studying, tex-math")' >/dev/null || {
    printf 'FAIL skills-after-compact dropped the skills after a malformed line\n'
    exit 1
  }
printf 'ok skills-after-compact-malformed\n'
: >"$repo/sac-empty.jsonl"
expect_quiet skills-after-compact-empty skills-after-compact.sh "{\"transcript_path\":\"$repo/sac-empty.jsonl\"}"
expect_quiet skills-after-compact-no-transcript skills-after-compact.sh '{}'

# agent-mode.sh adds nothing in manual mode, and the mode line and rules in autonomous mode
tested+=(agent-mode.sh)
mode_state=$repo/mode-state
XDG_STATE_HOME=$mode_state expect_quiet agent-mode-manual agent-mode.sh '{"session_id":"s1"}'
mkdir -p "$mode_state/agent-mode"
echo autonomous >"$mode_state/agent-mode/s1"
rules_first=$(head -n1 "$hooks/../skills/claude/autonomous/rules.md")
[ -n "$rules_first" ] || {
  printf 'FAIL the autonomous rules.md has no first line to look for\n'
  exit 1
}
XDG_STATE_HOME=$mode_state "$hooks/agent-mode.sh" <<<'{"session_id":"s1"}' |
  jq -e --arg first "$rules_first" '.hookSpecificOutput.additionalContext | startswith("Mode: autonomous") and contains($first)' >/dev/null || {
    printf 'FAIL agent-mode did not give the mode line and rules\n'
    exit 1
  }
printf 'ok agent-mode-autonomous\n'
XDG_STATE_HOME=$mode_state expect_quiet agent-mode-per-session agent-mode.sh '{"session_id":"s2"}'

# git config eric-agent.autonomous on makes every session in that repo autonomous, unless the session says off
git init -q "$repo/auto"
git -C "$repo/auto" config eric-agent.autonomous on
auto_in() { printf '{"session_id":"%s","cwd":"%s"}' "$1" "$2"; }
XDG_STATE_HOME=$mode_state "$hooks/agent-mode.sh" <<<"$(auto_in s2 "$repo/auto")" |
  jq -e '.hookSpecificOutput.additionalContext | startswith("Mode: autonomous")' >/dev/null || {
    printf 'FAIL agent-mode ignored the repo setting\n'
    exit 1
  }
printf 'ok agent-mode-repo\n'
echo manual >"$mode_state/agent-mode/s3"
XDG_STATE_HOME=$mode_state expect_quiet agent-mode-repo-session-off agent-mode.sh "$(auto_in s3 "$repo/auto")"
git init -q "$repo/plain"
XDG_STATE_HOME=$mode_state expect_quiet agent-mode-other-repo agent-mode.sh "$(auto_in s2 "$repo/plain")"

# chat-state.sh prints a session's state and its last message, cut to the line limit
chat_state=$hooks/../skills/claude/managing-chats/scripts/chat-state.sh
chat_home=$repo/chat-home
mkdir -p "$repo/chat-bin" "$chat_home/.claude/projects/-w"
cat >"$repo/chat-bin/claude" <<'EOF'
#!/bin/sh
echo '[{"name":"one","status":"idle","sessionId":"s1","cwd":"/w"},
  {"name":"two","status":"busy","sessionId":"s2","cwd":"/w"},
  {"name":"two","status":"idle","sessionId":"s3","cwd":"/w"}]'
EOF
chmod +x "$repo/chat-bin/claude"
{
  jq -nc '{type:"mode",mode:"default"}'
  jq -nc '{type:"user",message:{content:"hi"}}'
  jq -nc '{type:"assistant",message:{content:[{type:"text",text:"old"}]}}'
  jq -nc '{type:"assistant",message:{content:[{type:"text",text:"first\nsecond\nthird"}]}}'
  jq -nc '{type:"assistant",isSidechain:true,message:{content:[{type:"text",text:"subagent"}]}}'
  jq -nc '{type:"assistant",message:{content:[{type:"tool_use",name:"Bash"}]}}'
  printf '{"type":"assistant","message":{"con'
} >"$chat_home/.claude/projects/-w/s1.jsonl"
chat_out=$(HOME=$chat_home PATH=$repo/chat-bin:$PATH "$chat_state" one 2)
[ "$chat_out" = "state: idle
cwd: /w
transcript: $chat_home/.claude/projects/-w/s1.jsonl

first
second
(first 2 of 3 lines, pass a larger LINES for the rest)" ] || {
  printf 'FAIL chat-state printed: %s\n' "$chat_out"
  exit 1
}
printf 'ok chat-state\n'
# a name no session has, or more than one has, is an error
for chat in none two; do
  if HOME=$chat_home PATH=$repo/chat-bin:$PATH "$chat_state" "$chat" >/dev/null 2>&1; then
    printf 'FAIL chat-state accepted the name %s\n' "$chat"
    exit 1
  fi
  printf 'ok chat-state-%s\n' "$chat"
done

# chat-log.py shows what the user typed, including mid-turn, and leaves out what the harness added
bin=$hooks/../bin
log=$repo/chat-log.jsonl
{
  jq -nc '{type:"api-request-blob",message:{role:"user",content:"blob"}}'
  jq -nc '{type:"user",timestamp:"2026-12-01T12:00:00Z",message:{content:"typed<system-reminder>added</system-reminder>"}}'
  jq -nc '{type:"user",origin:{kind:"task-notification"},message:{content:"notice"}}'
  jq -nc '{type:"attachment",timestamp:"2026-12-01T12:01:00Z",attachment:{type:"queued_command",commandMode:"prompt",origin:{kind:"human"},prompt:"midturn"}}'
  jq -nc '{type:"assistant",timestamp:"2026-12-01T12:02:00Z",message:{content:[{type:"text",text:"reply"},{type:"tool_use",name:"Bash",input:{command:"ls"}}]}}'
  jq -nc '{type:"user",timestamp:"2026-12-01T12:03:00Z",message:{content:[{type:"tool_result",is_error:true,content:"boom"}]}}'
  printf '{"type":"assistant","message":{"con'
} >"$log"
expect_log() {
  local name=$1 want=$2 got
  shift 2
  got=$(TZ=UTC "$bin/chat-log.py" "$log" "$@" | tail -n +2)
  [ "$got" = "$want" ] || {
    printf 'FAIL chat-log-%s printed: %s\n' "$name" "$got"
    exit 1
  }
  printf 'ok chat-log-%s\n' "$name"
}
expect_log messages 'L2 2026-12-01 12:00 user: typed
L4 2026-12-01 12:01 user: midturn
L5 2026-12-01 12:02 claude: reply'
expect_log tools 'L5 2026-12-01 12:02 tool: Bash {"command": "ls"}
L6 2026-12-01 12:03 error: boom' -t --since '2026-12-01 12:02' -g 'LS|boom'
expect_log cut 'L2 2026-12-01 12:00 user: ty
    (first 2 of 5 characters, raise -c for the rest)' -u -c 2 --until '2026-12-01 12:01'

# wait-ci.sh waits until every run of the commit is done, and fails when one failed
git init -q "$repo/ci"
git -C "$repo/ci" -c user.name=t -c user.email=t@t commit -q --allow-empty -m x
mkdir "$repo/ci-bin"
# the first call lists no run, the second a running one, and later ones the finished run
cat >"$repo/ci-bin/gh" <<EOF
#!/bin/sh
[ "\$2" = list ] || { echo '  failed: job / step'; exit; }
echo x >>"$repo/ci-calls"
case \$(wc -l <"$repo/ci-calls" | tr -d ' ') in
1) echo '[]' ;;
2) echo '[{"databaseId":1,"workflowName":"check","status":"in_progress","conclusion":"","url":"u"}]' ;;
*) echo "[{\"databaseId\":1,\"workflowName\":\"check\",\"status\":\"completed\",\"conclusion\":\"\$CI_RESULT\",\"url\":\"u\"}]" ;;
esac
EOF
chmod +x "$repo/ci-bin/gh"
for want in 'success 0' 'failure 1'; do
  : >"$repo/ci-calls"
  status=0
  ci_out=$(cd "$repo/ci" && CI_RESULT=${want% *} WAIT_CI_INTERVAL=0 PATH=$repo/ci-bin:$PATH "$bin/wait-ci.sh") || status=$?
  [ "$status" = "${want#* }" ] && [[ $ci_out == "${want% *} check u"* ]] && [ "$(wc -l <"$repo/ci-calls")" -eq 3 ] || {
    printf 'FAIL wait-ci on %s: exit %s, printed: %s\n' "$want" "$status" "$ci_out"
    exit 1
  }
  printf 'ok wait-ci-%s\n' "${want% *}"
done

# the pdf scripts name pages with no text, such as scans, on stderr. a stub pdftotext copies the file
if command -v fd >/dev/null; then
  mkdir "$repo/pdf-bin" "$repo/pdfs"
  printf '#!/bin/sh\ncat -- "$2" >"$3"\n' >"$repo/pdf-bin/pdftotext"
  chmod +x "$repo/pdf-bin/pdftotext"
  # pdftotext ends every page with a form feed, so pages 2, 3, and 5 of part.pdf have no text
  printf 'one\n\fTwo two\n\f' >"$repo/pdfs/match.pdf"
  printf 'a\n\f\f\fb\n\f\f' >"$repo/pdfs/part.pdf"
  printf '\f\f' >"$repo/pdfs/scan.pdf"
  # stdout and stderr, sorted since pdf-grep reads the pdfs in parallel
  expect_pdf() {
    local name=$1 script=$2 want=$3 got
    shift 3
    got=$(cd "$repo/pdfs" && XDG_CACHE_HOME=$repo/pdf-cache PATH=$repo/pdf-bin:$PATH "$bin/$script" "$@" 2>&1 | tr -d '\f' | LC_ALL=C sort)
    [ "$got" = "$want" ] || {
      printf 'FAIL %s printed: %s\n' "$name" "$got"
      exit 1
    }
    printf 'ok %s\n' "$name"
  }
  part='pdf-text: no text to read or search on p. 2-3,5 of 5: part.pdf'
  expect_pdf pdf-grep pdf-grep.sh "2	./match.pdf	p. 2
pdf-text: no text to read or search on p. 1-2 of 2: ./scan.pdf
${part/part.pdf/.\/part.pdf}" two
  expect_pdf pdf-context pdf-context.sh "p4: b
$part" -C 0 b part.pdf
  expect_pdf pdf-text pdf-text.sh "a
b
$part" part.pdf
  # only the pages asked for count
  expect_pdf pdf-text-range pdf-text.sh "b
pdf-text: no text to read or search on p. 3 of 5: part.pdf" part.pdf 3 4
  expect_pdf pdf-text-quiet pdf-text.sh a part.pdf 1
else
  printf 'skip the pdf scripts: fd is not on PATH\n'
fi

# web-text.sh prints a whole page, and fails on a near-empty page that has scripts
if command -v pandoc >/dev/null; then
  {
    printf '<html><script>hidden()</script><body>'
    printf '<p>line %s</p>' $(seq 3000)
    printf '</body></html>'
  } >"$repo/page.html"
  page=$("$bin/web-text.sh" "$repo/page.html")
  [ "$(grep -c '^line' <<<"$page")" -eq 3000 ] && [[ $page != *hidden* ]] || {
    printf 'FAIL web-text did not print the whole page as text\n'
    exit 1
  }
  printf 'ok web-text\n'
  printf '<html><body><div id="root"></div><script src="app.js"></script></body></html>' >"$repo/page.html"
  if "$bin/web-text.sh" "$repo/page.html" >/dev/null 2>&1; then
    printf 'FAIL web-text accepted a page that needs javascript\n'
    exit 1
  fi
  printf 'ok web-text-javascript\n'
else
  printf 'skip web-text: pandoc is not on PATH\n'
fi

# prompt-timeout.sh denies every approval prompt and question box after the wait
tested+=(prompt-timeout.sh)
prompt_in() { jq -nc --arg t "$1" '{hook_event_name:"PermissionRequest",tool_name:$t,tool_input:{}}'; }
start=$(date +%s)
PROMPT_TIMEOUT=2 "$hooks/prompt-timeout.sh" <<<"$(prompt_in Bash)" |
  jq -e '.hookSpecificOutput | .hookEventName == "PermissionRequest" and .decision.behavior == "deny" and (.decision.message | contains("2 seconds"))' >/dev/null || {
    printf 'FAIL prompt-timeout did not deny a prompt nobody answered\n'
    exit 1
  }
(($(date +%s) - start >= 2)) || {
  printf 'FAIL prompt-timeout did not wait before denying\n'
  exit 1
}
for tool in Edit mcp__claude_ai_Todoist__delete-object; do
  PROMPT_TIMEOUT=0 "$hooks/prompt-timeout.sh" <<<"$(prompt_in "$tool")" |
    jq -e '.hookSpecificOutput.decision.behavior == "deny"' >/dev/null || {
      printf 'FAIL prompt-timeout left a prompt waiting: %s\n' "$tool"
      exit 1
    }
done
PROMPT_TIMEOUT=0 "$hooks/prompt-timeout.sh" <<<"$(prompt_in AskUserQuestion)" |
  jq -e '.hookSpecificOutput.decision | .behavior == "deny" and (.message | contains("question"))' >/dev/null || {
    printf 'FAIL prompt-timeout left a question waiting\n'
    exit 1
  }
printf 'ok prompt-timeout\n'

# every script settings.json runs from this directory
# guard/checks_test.go covers every agent-guard check
configured=$(jq -r '.hooks | to_entries[] | .value[] | .hooks[] | .command // empty | select(startswith("\"$HOME/.agents/hooks/"))' "$settings" |
  sed -E 's#.*/##; s/"//g; s/ .*//' | sort -u)
# a test skipped for a missing tool still counts, since it printed its skip line
covered=$(printf '%s\n' "${tested[@]}" "${skipped[@]}" | sort -u)
[ "$configured" = "$covered" ] || {
  printf 'configured hook coverage mismatch\nexpected:\n%s\ncovered:\n%s\n' "$configured" "$covered" >&2
  exit 1
}
printf 'all configured hooks covered\n'
