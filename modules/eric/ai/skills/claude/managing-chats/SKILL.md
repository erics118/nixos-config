---
name: managing-chats
description: Use before opening another Claude chat in a Rex tab, and when checking on, messaging, or closing one.
---

# managing-chats

## Subagent or chat

In autonomous mode, use subagents. Open a chat only for work the user wants to manage by hand.

When the user says to merge into a chat, he just means handoff into that chat.

## Open

Use one name for the tab and the session, `eric-agent-scratch-<topic>`. The guard lets you close a
tab only by that prefix.

```bash
rex window new eric-agent-scratch-NAME --cwd DIR --focus=false --json -- \
  direnv exec DIR claude -n eric-agent-scratch-NAME \
  --model claude-opus-5-5 --effort high --permission-mode auto "PROMPT"
```

- Without `--cwd`, the chat opens in the home folder and stops at a trust prompt
- Give the chat your own permission mode. In a different one, your messages wait for the user's
  approval

Put the task in a file, written as `~/.claude/skills/handoff/SKILL.md` says. PROMPT is then:

```text
Do the task in PATH. Write your full report to REPORT. Start your last reply with the outcome in
one line, then REPORT's path, and add nothing else.
```

## Wait

Call SendMessage with `to` set to the chat's name, `notify_when_idle: true`, and an empty message.
One notice comes when its turn ends, and quotes the first words of its last reply. Until then, do
other work or end your turn. Ask for a new notice with each message you send it.

## Read

Stop at the first one that answers you:

1. The notice
2. `~/.claude/skills/managing-chats/scripts/chat-state.sh NAME [LINES]`, with the session's full
   name. It prints the chat's state and its last message, 20 lines unless you give LINES
3. The part of REPORT you need
4. `rex capture`, only for something on the screen, such as a prompt the chat is stuck on

Give the user the outcome and REPORT's path, not its text.

## Close

Close a chat you opened once its work is done. For any other tab, tell the user its name.

1. Run `chat-state.sh`. It must say `idle`. A chat whose turn ended still shows `busy` while a
   background command it started runs, and closing the tab kills that command.
2. Run `git status --short` in each folder it worked in. Have the chat commit or explain what is
   left.
3. Run `rex window close eric-agent-scratch-NAME`. This ends the chat and its tab together.
4. Run `rex window ls`. The tab must be gone.

`claude --resume <session id>` reopens a closed chat. The id is the transcript's file name.
