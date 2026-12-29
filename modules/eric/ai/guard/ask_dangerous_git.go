package main

import (
	"slices"
	"strings"

	"agent-guard/internal/cli"
	"agent-guard/internal/ghpolicy"
	"agent-guard/internal/shell"
	"agent-guard/internal/workspace"
)

// prompt before git commands that rewrite history or discard uncommitted work, except in a repo the user made autonomous.
// asks rather than denies, so anything genuinely wanted is one confirmation away
func askDangerousGit(h *hook) decision {
	for i, c := range h.calls {
		forcedCheckout := c.Program() == "gh" && ghpolicy.DiscardsWork(ghpolicy.Resolve(c.Argv))
		isPath := func(w string) bool { return slices.ContainsFunc(h.paths(c, w), workspace.Exists) }
		r, ok := c.Git()
		if !forcedCheckout && !(ok && dangerousGit(r, isPath)) {
			continue
		}
		// "" when the guard cannot tell the repo, which neither exception covers
		repo := c.Repo()
		if c.GitElsewhere() || h.configOverride().kind != allow {
			repo = ""
		}
		if !autonomousRepo(repo) && !(ok && (scratchCleanup(r, repo) || h.scratchRepo(c, repo) || h.scratchDiscard(i, r, repo))) {
			return ask("This git command rewrites history or discards uncommitted work. Approve it, or run it yourself.")
		}
	}
	return decision{}
}

// autonomousRepo reports a repo with git config eric-agent.autonomous on, which only the user sets
func autonomousRepo(repo string) bool {
	return repo != "" && workspace.GitOut(repo, "config", "--get", "eric-agent.autonomous") == "on"
}

// scratchCleanup reports deleting only scratch branches, or dropping one stash made on a scratch branch.
// throwaway work is deleted when its task ends, so this never asks
func scratchCleanup(r cli.Result, repo string) bool {
	sub := shell.GitSub(r)
	switch {
	case shell.At(sub, 0) == "branch":
		return len(r.Operands) > 0 && !slices.ContainsFunc(r.Operands, func(b string) bool { return !strings.HasPrefix(b, agentScratch) })
	case shell.At(sub, 0) == "stash" && shell.At(sub, 1) == "drop" && len(r.Operands) <= 1 && repo != "":
		ref := shell.At(r.Operands, 0)
		if ref == "" {
			ref = "stash@{0}"
		} else if !strings.HasPrefix(ref, "stash@{") {
			ref = "stash@{" + ref + "}"
		}
		for _, line := range strings.Split(workspace.GitOut(repo, "stash", "list", "--format=%gd %gs"), "\n") {
			if subject, found := strings.CutPrefix(line, ref+" "); found {
				return strings.HasPrefix(subject, "On "+agentScratch) || strings.HasPrefix(subject, "WIP on "+agentScratch)
			}
		}
	}
	return false
}

// scratchRepo reports a call that runs in a repo of its own inside a scratch folder, there already or made by the command.
// a linked worktree there shares its branches with a real repo, so it does not count
func (h *hook) scratchRepo(c shell.Call, repo string) bool {
	if repo == "" {
		return false
	}
	if h.inNewRepo(c) {
		return true
	}
	top := workspace.GitOut(repo, "rev-parse", "--show-toplevel")
	return (c.SureDir() || c.NamesRepo()) && inScratchFolder.MatchString(top) && !linkedWorktree(repo)
}

// movesOtherRefs reports a rebase that can move a branch other than the checked-out one, or run commands of its own
func movesOtherRefs(r cli.Result, repo string) bool {
	return !headOnly(r) || r.Has("--update-refs", "-x", "--exec").Possible() ||
		slices.ContainsFunc(shell.Settings(r), func(s shell.GitSetting) bool { return s.Key == "rebase.updaterefs" }) ||
		workspace.GitOut(repo, "config", "--type=bool", "--get", "rebase.updateRefs") == "true"
}

// scratchDiscard reports h.calls[i] discarding work only in a worktree on a scratch branch, or moving only that branch.
// a cd that can fail, or another call that can switch branches, may run it on another branch
func (h *hook) scratchDiscard(i int, r cli.Result, repo string) bool {
	switch shell.At(shell.GitSub(r), 0) {
	// a checkout with these can reset, make, or leave a branch
	case "checkout":
		if r.Has("-f", "--force", "-b", "-B", "--orphan").Possible() {
			return false
		}
	case "rebase":
		if repo == "" || movesOtherRefs(r, repo) {
			return false
		}
	case "restore", "clean", "reset":
	default:
		return false
	}
	c := h.calls[i]
	if repo == "" || !(c.SureDir() || c.NamesRepo()) || !linkedWorktree(repo) || !onAgentScratchBranch(repo) {
		return false
	}
	top := repoTop(repo)
	for j, m := range h.calls {
		mr, ok := m.Git()
		ghCheckout := m.Program() == "gh" && ghpolicy.Resolve(m.Argv).Is("gh", "pr", "checkout") != cli.No
		if j != i && (ghCheckout || (ok && movesHead(mr) && slices.Contains([]string{"", top}, moverRepo(m)))) {
			return false
		}
	}
	return true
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
