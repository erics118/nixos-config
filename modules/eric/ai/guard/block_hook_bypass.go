package main

import (
	"regexp"
	"slices"

	"agent-guard/internal/cli"
	"agent-guard/internal/shell"
)

var (
	hooksPathKey = regexp.MustCompile(`^core\.hookspath$`)
	// .git/hooks, including worktree and submodule variants (.git/worktrees/<id>/hooks, .git/modules/<p>/hooks)
	gitHooksPath = regexp.MustCompile(`(?:^|[/=])\.git/(?:[^/\s]+/)*hooks/`)
	gitHooksName = regexp.MustCompile(`(?:^|[^\w.])(\.git/(?:[^/\s,()]+/)*hooks/[^\s,()]+)`)
	// .git/info/attributes holds the agent-verbatim and agent-generated opt-outs, so only the user edits it
	gitInfoAttrPath = regexp.MustCompile(`(?:^|[/=])\.git/(?:[^/\s]+/)*info/attributes$`)
)

const gitHookReason = "is under .git/hooks. Agents never add or change git hooks. The user owns them, and they run on commit and push."

var (
	isGitHook     = pathIs(gitHooksPath)
	isGitInfoAttr = pathIs(gitInfoAttrPath)
)

// block the ways an agent could bypass or repoint git's hooks: setting core.hooksPath, a write onto a hook under
// .git/hooks, mv or trash of the hooks folder or a hook, or skipping the hooks git runs with --no-verify or commit -n
func blockHookBypass(h *hook) decision {
	for _, c := range h.calls {
		g, ok := c.Git()
		if !ok {
			continue
		}
		if setsConfigKey(g, hooksPathKey) {
			return deny("Only the user sets core.hooksPath. Repointing it moves git's hooks and bypasses the repo's pre-commit, commit-msg, and pre-push hooks.")
		}
		if skipsHooks(g) {
			return deny("Agents never skip git hooks with --no-verify or commit -n. The repo's pre-commit, commit-msg, pre-merge-commit, and pre-push hooks enforce its policy.")
		}
	}
	if w, ok := writeOnto(h, isGitHook); ok {
		return deny(w.report(isGitHook) + " " + gitHookReason)
	}
	if name, ok := movesHooks(h); ok {
		return deny(name + " " + gitHookReason)
	}
	if _, ok := writeOnto(h, isGitInfoAttr); ok {
		return deny("Only the user edits .git/info/attributes. It holds the agent-verbatim and agent-generated opt-outs.")
	}
	if name, ok := namedByNonReader(h, gitHooksName, isGitHook); ok {
		return deny(name + " " + gitHookReason)
	}
	if scriptNames(h, gitHooksName) {
		return deny("This script writes under .git/hooks. Agents never add or change git hooks.")
	}
	return decision{}
}

// movesHooks reports an mv source or a trash operand that is the hooks folder or a file under it,
// which a write check never sees, since it reads only where a write lands
func movesHooks(h *hook) (string, bool) {
	for _, c := range h.calls {
		ops := c.Parsed().Operands
		switch c.Program() {
		case "mv":
			ops = ops[:max(len(ops)-1, 0)]
		case "trash":
		default:
			continue
		}
		for _, w := range ops {
			// a name below p is under .git/hooks when p is the folder itself or anything in it
			if slices.ContainsFunc(h.paths(c, w), func(p string) bool { return linked(isGitHook)(p + "/x") }) {
				return w, true
			}
		}
	}
	return "", false
}

// skipsHooks reports a git command that skips the hooks git would run: --no-verify on commit, merge, pull, push,
// rebase, or am, and -n on commit, where it means --no-verify (-n is dry-run or no-stat elsewhere)
func skipsHooks(r cli.Result) bool {
	switch shell.At(shell.GitSub(r), 0) {
	case "commit":
		return r.Has("--no-verify", "-n").Possible()
	case "merge", "pull", "push", "rebase", "am":
		return r.Has("--no-verify").Possible()
	}
	return false
}
