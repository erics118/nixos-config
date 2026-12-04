package main

import (
	"slices"

	"agent-guard/internal/cli"
	"agent-guard/internal/ghpolicy"
	"agent-guard/internal/shell"
	"agent-guard/internal/workspace"
)

// prompt before git commands that rewrite history or discard uncommitted work.
// asks rather than denies, so anything genuinely wanted is one confirmation away
func askDangerousGit(h *hook) decision {
	for _, c := range h.calls {
		forcedCheckout := c.Program() == "gh" && ghpolicy.DiscardsWork(ghpolicy.Resolve(c.Argv))
		isPath := func(w string) bool { return slices.ContainsFunc(h.paths(c, w), workspace.Exists) }
		if r, ok := c.Git(); forcedCheckout || (ok && dangerousGit(r, isPath)) {
			return ask("This git command rewrites history or discards uncommitted work. Approve it, or run it yourself.")
		}
	}
	return decision{}
}

// dangerousGit reports a git command that rewrites history or discards work. isPath tells a path from a commit or branch.
// an option that makes it safe must be certain, and one that makes it dangerous only possible
func dangerousGit(r cli.Result, isPath func(string) bool) bool {
	if r.Help() {
		return false
	}
	sub := shell.GitSub(r)
	notPath := func(w string) bool { return !isPath(w) }
	switch shell.At(sub, 0) {
	case "filter-branch":
		return true
	// replace makes history read as other commits, and -d takes that back
	case "replace":
		return r.Has("-l", "--list") != cli.Yes
	case "rebase":
		return r.Has("--continue", "--abort", "--quit") != cli.Yes
	// a reset moves the branch when it names a commit. one that only unstages names paths, or nothing
	case "reset":
		return r.Has("--hard", "--merge", "--keep", "--soft").Possible() ||
			(len(r.Pathspecs) == 0 && slices.ContainsFunc(r.Operands, notPath))
	case "reflog":
		return shell.At(sub, 1) == "expire"
	// clean deletes without -f where clean.requireForce is off, and -i deletes what the user picks
	case "clean":
		return r.Has("-n", "--dry-run") != cli.Yes
	case "stash":
		return shell.At(sub, 1) == "drop" || shell.At(sub, 1) == "clear"
	// a checkout of a path, named after -- or existing, discards its changes
	case "checkout":
		return r.Has("-f", "-B", "--force").Possible() || len(r.Pathspecs) > 0 || slices.ContainsFunc(r.Operands, isPath)
	case "switch":
		return r.Has("-f", "-C", "--force", "--force-create", "--discard-changes").Possible()
	case "worktree":
		return shell.At(sub, 1) == "remove" && r.Has("-f", "--force").Possible()
	case "branch":
		return r.Has("-D").Possible() || (r.Has("-d", "--delete").Possible() && r.Has("-f", "--force").Possible())
	// restore discards worktree changes unless it only unstages with --staged and no --worktree
	case "restore":
		return r.Has("-S", "--staged") != cli.Yes || r.Has("-W", "--worktree").Possible()
	}
	return false
}
