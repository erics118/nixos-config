# Agent stack

Claude Code, Codex, and pi share one instruction file and one set of skills.

- `AGENTS-global.md` is linked as `~/.claude/CLAUDE.md`, `~/.codex/AGENTS.md`, and
  `~/.pi/agent/AGENTS.md`. pi-only rules live in `pi/APPEND_SYSTEM.md`.
- Skills:
  - `skills/shared/`: all three tools, through `~/.claude/skills` and `~/.agents/skills`
  - `skills/codex/`: Codex and pi, through `~/.agents/skills`
  - `skills/claude/`: Claude only
- Subagents live in `claude/agents/`, `codex/agents/`, and `pi/agents/`, linked as
  `~/.claude/agents`, `~/.codex/agents`, and `~/.pi/agent/agents`.
  - Each tool has `auditor` and `recall`. Claude and Codex also have `researcher`. pi uses its
    built-in one.
- The guard is `agent-guard`, a Go binary that `modules/overlays/agent-guard.nix` builds from
  `guard/`. Claude (`claude/settings.json`), Codex (`codex/hooks.json`), and pi
  (`pi/extensions/guards.ts`) run it from PATH. A change under `guard/` goes live with
  `just switch`. When the binary is missing, hangs, or prints bad output, the call is blocked.
- `hooks/` holds hook scripts that guard nothing: reminders, the autonomous mode line, and tmux
  bells. It is linked whole as `~/.agents/hooks`, so a change there is live at once. Codex runs
  the ones in `codex/hooks.json` only after you trust them with `/hooks`, and again after an entry
  there changes.
- `bin/` holds commands only agents run. It is linked whole as `~/.agents/bin`, so a change there
  is live at once.
- Autonomous mode is Claude-only. The `/autonomous` skill runs `bin/agent-mode.sh on|off`. In that
  mode, `hooks/agent-mode.sh` sends `Mode: autonomous` plus the skill's `rules.md` on each prompt.

## Guards

`guard/checks.go` is the ordered table of checks and the tools each runs on. Each check has its
own file, whose doc comment is the full rule. The list below is a map, not the spec.

Codex has no "ask" decision, so under Codex every ask becomes a deny. `codex/rules/default.rules`
also forbids `git push` and `gh pr` writes there.

Before a shell command:

- `git-add-before-nix`: notes untracked new files before a flake evaluation
- `strip-claude-attribution`: removes Claude attribution from commit messages
- `block-global-search`: no search rooted at `/`, `~`, or another filesystem-wide directory
- `block-unresolved-write`: no write to a path the guard cannot place, except under
  `.eric/scratch/`
- `block-symlink-clobber`: no write onto a symlink
- `ask-dangerous-git`: asks before reset, clean, a checkout over existing paths, and other
  history changes
- `ask-defaults-write`: asks before `defaults` changes app or system settings
- `ask-system-switch`: asks before a command that activates the system configuration
- `block-agent-push`: pushes follow `git config eric-agent.push` (`off` by default, `ask`,
  `branch`, or `on`). An `eric-agent-scratch-` branch is never pushed
- `block-gh-write`: `gh` is read-only. `guard/internal/ghpolicy/gh.go` classifies every gh
  command
- `block-agent-commit`: commits, merges, rebases, and other branch moves follow
  `git config eric-agent.commit` (`off` by default, `ask`, `branch`, or `on`). An agent's own
  `eric-agent-scratch-` branch needs no setting
- `block-git-config-edit`: git config changes go through `git config`, and ref and `HEAD` changes
  through git. Only the user sets the `eric-agent`, `alias`, `include`, and `safe.directory` keys,
  and stored keys that run a command or reroute a push
- `block-hook-bypass`: no skipping or repointing the git hooks, and no write to
  `.git/info/attributes`, which holds the `agent-verbatim` and `agent-generated` opt-outs
- `block-eric-top`: no stray entry at the top of a `.eric/` folder
- `block-shell-edit`: no shell writes onto git-tracked text files, so edits go through the edit tool
- `block-sudo-probe`: no `sudo -n` on macOS, where Touch ID approves a plain `sudo`
- `block-exec-flags`: no flags that make a read-only tool run commands or write files
- `block-rm`: no `rm` or other deletes, since `trash` keeps a way back
- `block-worktree`: worktrees go under the main repo's `.eric/worktrees/`, made with
  `new-worktree.sh`
- `block-agent-worktree`: no Agent call with `isolation: "worktree"`
- `block-mux-kill`: no killing the user's tmux or rex sessions, windows, or panes. The agent's
  own, labelled `eric-agent-scratch-`, are fine
- `warn-pipe-head-tail`: warns when output piped into `head` or `tail` is dropped unsaved
- `warn-nix-shell-installed`: warns when `nix shell` fetches a program already on PATH

Before a file read or edit:

- `deny-symlink-path`: use the real path, not a managed symlink
- `load-repo-instructions`: a file in another repo gets that repo's `AGENTS.md` once per session
- `note-durable-write`: the first write into memory, notes, or a handoff gets a note on sourcing
- `block-smart-punct`: smart punctuation becomes ASCII
- `block-write-tracked`: no whole-file Write over a git-tracked file
- `block-git-config-edit` and `block-eric-top` also run on Write and Edit

After an edit:

- `treefmt-on-edit` formats the file
- `warn-comment-block` flags long comment blocks

Before a Claude in Chrome navigation:

- `block-browser-url` keeps the agent off the Google hosts listed in its file. It sees only
  `navigate`, not a page reached by a click or a script

Before a claude.ai artifact or Claude Doc is made or changed:

- `block-unasked-artifact` denies it unless the user's latest typed message names an artifact, a
  Claude Doc, or publishing. It denies rather than asks, since an ask prompt stalls the turn. Its
  file lists the tools it covers

The guard denies any command it cannot parse. It catches agent mistakes and is not a sandbox: a
script file, a Makefile, or a justfile hides what it runs.

## pi

- `ai.nix` links extensions in `pi/extensions/` per file into `~/.pi/agent/extensions`, so a new
  extension needs `just switch`.
- pi loads every `.ts` in `extensions/` as an extension, so helpers live in `pi/lib/`.

## Tests

- `go test ./...` in `guard/` holds each check's cases in `guard/checks_test.go`, and fails when
  a check has none.
- `hooks/test.sh` tests the hook scripts. It fails when a script that `claude/settings.json` runs
  has no test.
- `consistency.sh` runs as the `agent-config` flake check, so `just check` and CI run it. It
  keeps the harness configs, this README's check names, and the agent bodies in step. It also
  checks that every guard hook command fails closed.
- CI's `ai-agent-tests` job in `.github/workflows/check.yml` runs `hooks/test.sh` and
  `pi/tests`. Run its steps from the repo root with `go` from the devShell.
- A new check is one file, one row in `checks.go`, cases in `checks_test.go`, and a line here.
