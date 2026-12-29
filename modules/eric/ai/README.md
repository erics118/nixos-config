# Agent stack

Claude Code is the one maintained tool. Codex stays for the `consulting-codex` skill, and pi is
unmaintained. Both still read the same instructions and shared skills.

- `AGENTS-global.md` is linked as `~/.claude/CLAUDE.md`, and for Codex and pi.
- Skills: `skills/shared/` goes to every tool, and `skills/claude/` to Claude only.
- Subagents live in `claude/agents/`.
- The guard is `agent-guard`, a Go binary that `modules/overlays/agent-guard.nix` builds from
  `guard/`. Claude (`claude/settings.json`), Codex (`codex/hooks.json`), and pi
  (`pi/extensions/guards.ts`) run it from PATH. A change under `guard/` goes live with
  `just switch`. When the binary is missing, hangs, or prints bad output, the call is blocked.
- `hooks/` holds the other hook scripts. It is linked whole as `~/.agents/hooks`, so a change there
  is live at once. Codex runs the ones in `codex/hooks.json` only after you trust them with
  `/hooks`, and again after an entry there changes.
- `bin/` holds commands only agents run. It is linked whole as `~/.agents/bin`, so a change there
  is live at once.
- `git config eric-agent.commit`, `eric-agent.push`, and `eric-agent.autonomous` set what agents may
  do in a repo. Only you can change them.
- Autonomous mode is Claude-only. `/autonomous on` or `off` sets it for one conversation, over the
  repo's setting.

## Guards

`guard/checks.go` lists the checks and the tools each runs on. The comment on each check says what
it does and why.

The guard catches agent mistakes and is not a sandbox: a script file, a Makefile, or a justfile
hides what it runs.

Codex has no "ask" decision, so under Codex every ask becomes a deny. `codex/rules/default.rules`
also forbids `git push` and `gh pr` writes there.

## pi

- `ai.nix` links extensions in `pi/extensions/` per file into `~/.pi/agent/extensions`, so a new
  extension needs `just switch`.
- pi loads every `.ts` in `extensions/` as an extension, so helpers live in `pi/lib/`.

## Tests

- `go test ./...` in `guard/` holds each check's cases in `guard/checks_test.go`, and fails when
  a check has none.
- `hooks/test.sh` tests the hook scripts, `chat-state.sh` in the managing-chats skill, and
  `chat-log.py`, `wait-ci.sh`, `web-text.sh`, and the PDF scripts in `bin/`. It fails when a
  script that `claude/settings.json` runs has no test.
- `consistency.sh` runs as the `agent-config` flake check, so `just check` and CI run it. It
  checks the hook wiring, such as that a missing guard blocks calls instead of allowing them.
- CI's `ai-agent-tests` job in `.github/workflows/check.yml` runs `hooks/test.sh`.
- A new check is one file, one row in `checks.go`, and cases in `checks_test.go`.
