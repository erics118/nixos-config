# Agent stack

Claude Code, Codex, and pi share one instruction file and one set of skills.

- `AGENTS-global.md` is linked as `~/.claude/CLAUDE.md`, `~/.codex/AGENTS.md`, and `~/.pi/agent/AGENTS.md`. pi-only rules live in `pi/APPEND_SYSTEM.md`.
- `skills/shared/` goes to `~/.claude/skills` and `~/.agents/skills` (Codex and pi). `skills/claude/` is Claude-only. `skills/codex/` also goes to `~/.agents/skills`, so Codex and pi both get it.
- Subagents live in `claude/agents/`, `codex/agents/`, and `pi/agents/`, linked as `~/.claude/agents`, `~/.codex/agents`, and `~/.pi/agent/agents`. Each tool has `auditor` and `recall`. Claude and Codex also have `researcher`, and pi uses its built-in one. Codex agents cannot be made read-only, so read-only is only an instruction there.
- The guard is `agent-guard`, a Go binary built from `guard/` by `modules/overlays/agent-guard.nix` and run from PATH by Claude (`claude/settings.json`), Codex (`codex/hooks.json`), and pi (`pi/extensions/guards.ts`). A change under `guard/` goes live with `just switch`. When the binary is missing, hangs, or prints bad output, the call is blocked.
- Hook scripts that guard nothing (reminders, the autonomous mode line, tmux bells) live in `hooks/`, linked whole as `~/.agents/hooks`, so a change there is live at once. Codex runs the ones in `codex/hooks.json` only after you trust them with `/hooks`, and again after an entry there changes.
- Commands only agents run live in `bin/`, linked whole as `~/.agents/bin`, so a change there is live at once. Callers name them by path, with their extension. Each script's header says what it is for.
- Autonomous mode is Claude-only. The `/autonomous` skill runs `bin/agent-mode.sh on|off`, and on each prompt in that mode `hooks/agent-mode.sh` sends `Mode: autonomous` plus the skill's `rules.md`.

## Guards

`guard/checks.go` is the ordered table of checks and the tools each runs on, with one file per check. That file's doc comment is the full rule: the list below is a map, not the spec. Codex has no "ask" decision, so under Codex every ask becomes a deny, and `codex/rules/default.rules` also forbids `git push` and `gh pr` writes.

Before a shell command:

- `git-add-before-nix`: notes untracked new files before a flake evaluation
- `strip-claude-attribution`: removes Claude attribution from commit messages
- `block-global-search`: no search rooted at `/`, `~`, or another filesystem-wide directory
- `block-unresolved-write`: no write to a path the guard cannot place, except under `.eric/scratch/`
- `block-symlink-clobber`: no write onto a symlink
- `ask-dangerous-git`: asks before reset, clean, a checkout over existing paths, and other history changes
- `ask-defaults-write`: asks before `defaults` changes app or system settings
- `ask-system-switch`: asks before a command that activates the system configuration
- `block-agent-push`: pushes follow `git config eric-agent.push` (`off` by default, `ask`, `branch`, or `on`). An `eric-agent-scratch-` branch is never pushed
- `block-gh-write`: `gh` is read-only. `guard/internal/ghpolicy/gh.go` classifies every gh command
- `block-agent-commit`: commits, merges, rebases, and other branch moves follow `git config eric-agent.commit` (`off` by default, `ask`, `branch`, or `on`). An agent's own `eric-agent-scratch-` branch needs no setting
- `block-git-config-edit`: git config changes go through `git config`, and ref and `HEAD` changes through git. Only the user sets the `eric-agent`, `alias`, `include`, and `safe.directory` keys, and stored keys that run a command or reroute a push
- `block-hook-bypass`: no skipping or repointing the git hooks, and no write to `.git/info/attributes`, which holds the `agent-verbatim` and `agent-generated` opt-outs
- `block-eric-top`: no stray entry at the top of a `.eric/` folder
- `block-shell-edit`: no shell writes onto git-tracked text files, so edits go through the edit tool
- `block-sudo-probe`: no `sudo -n` on macOS, where Touch ID approves a plain `sudo`
- `block-exec-flags`: no flags that make a read-only tool run commands or write files
- `block-rm`: no `rm` or other deletes, since `trash` keeps a way back
- `block-worktree`: worktrees go under the main repo's `.eric/worktrees/`, made with `new-worktree.sh`
- `block-agent-worktree`: no Agent call with `isolation: "worktree"`
- `block-mux-kill`: no killing the user's tmux or rex sessions, windows, or panes. The agent's own, labelled `eric-agent-scratch-`, are fine
- `warn-pipe-head-tail`: warns when output piped into `head` or `tail` is dropped unsaved
- `warn-nix-shell-installed`: warns when `nix shell` fetches a program already on PATH

Before a file read or edit:

- `deny-symlink-path`: use the real path, not a managed symlink
- `load-repo-instructions`: a file in another repo gets that repo's `AGENTS.md` once per session
- `note-durable-write`: the first write into memory, notes, or a handoff gets a note on sourcing
- `block-smart-punct`: smart punctuation becomes ASCII
- `block-write-tracked`: no whole-file Write over a git-tracked file
- `block-git-config-edit` and `block-eric-top` also run on Write and Edit

After an edit: `treefmt-on-edit` formats the file, and `warn-comment-block` flags long comment blocks.

Before a Claude in Chrome navigation: `block-browser-url` keeps the agent off the Google hosts listed in its file. It sees only `navigate`, not a page reached by a click or a script.

Two rules hold across the checks. The guard parses each shell command once (`guard/internal/shell`), following `cd`, subshells, wrappers like `sudo` and `env`, and strings that run as shell, such as `bash -c`, `eval`, and git aliases. And whatever it cannot read, it denies: a command it cannot parse, a program named by a variable, or an option it cannot place makes the call count as a match for what a check denies. What it cannot see: code another language runs (`python -c`, a script file) gets only rough write checks, and a wrapper it does not model, such as `parallel`, hides its command. The gh and git option specs in `guard/internal/cli/specs/` are generated from the tools by `just guard-specs`, which fails when they drift.

The guard catches agent mistakes. It is not a sandbox, and a script file, a Makefile, or a justfile hides what it runs.

## pi

Extensions in `pi/extensions/` are linked per file into `~/.pi/agent/extensions` by `ai.nix`, so a new extension needs `just switch`. `guards.ts` runs no `Notification` or `SessionStart` hooks, so `tmux-agent-resume.ts` runs that hook itself. `pi/lib/` holds helpers for extensions, since pi loads every `.ts` in `extensions/` as an extension. `mcp.json` starts the `context7-mcp` and `cornell-confluence-mcp` wrappers from `ai.nix`, plus `railway mcp`.

## Tests

- `go test ./...` in `guard/` (the package build runs it too) holds each check's cases in `guard/checks_test.go`, and fails when a check has none.
- `hooks/test.sh` tests the hook scripts, and fails when a script `claude/settings.json` runs has no test.
- `consistency.sh` runs as the `agent-config` flake check, so `just check` and CI run it. It keeps the harness configs, this README's check names, and the agent bodies in step, and checks that every guard hook command fails closed.
- CI's `ai-agent-tests` job in `.github/workflows/check.yml` runs `hooks/test.sh` and `pi/tests`. Run its steps from the repo root with `go` from the devShell.
- A new check is one file, one row in `checks.go`, cases in `checks_test.go`, and a line here.
