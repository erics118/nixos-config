package main

import (
	"regexp"
	"slices"

	"agent-guard/internal/cli"
	"agent-guard/internal/shell"
)

// gate agent commits on `git config eric-agent.commit`: off (default), ask, branch (not main or master), or on.
// an eric-agent-scratch- branch is the agent's own, so commits that move only it need no setting
func blockAgentCommit(h *hook) decision {
	if d := h.configOverride(); d.kind != allow {
		return d
	}
	repos, d := h.gateRepos(commits)
	if d.kind != allow {
		return d
	}
	// a command that moves only the checked-out branch needs no setting on an eric-agent-scratch- branch,
	// the agent's own throwaway branch
	for dir, cmds := range repos {
		if !slices.ContainsFunc(cmds, movesOther) && onAgentScratchBranch(dir) {
			delete(repos, dir)
		}
	}
	branchMode := func(dir string, cmds []cli.Result) decision {
		if slices.ContainsFunc(cmds, movesOther) {
			return deny("This command can move a branch other than the checked-out one, which agent commits on a feature branch do not allow in this repo. Tell the user what to run.")
		}
		switch currentBranch(dir) {
		case "main", "master", "":
			return deny("Agent commits are allowed only on a feature branch in this repo. Create one, or tell the user the work is ready.")
		}
		return decision{}
	}
	return gate("commit", repos, branchMode,
		"Agent commits are off in this repo. Tell the user the work is ready so they commit it.",
		"Agent commits need approval in this repo. Approve this commit, or deny it and commit yourself.")
}

// a refspec whose destination, after the colon, is a local branch: refs/heads/<name> or a bare name
var localRefspec = regexp.MustCompile(`:(refs/heads/|[^/]*$)`)

// movesLocalBranch reports a fetch or pull that writes a local branch through a refspec such as feat:main.
// the first operand is the remote, and the rest are refspecs
func movesLocalBranch(r cli.Result) bool {
	return len(r.Operands) > 1 && slices.ContainsFunc(r.Operands[1:], localRefspec.MatchString)
}

// a branch command that force-moves, renames, or copies a branch, rather than creating or deleting one
func movesBranch(r cli.Result) bool {
	return r.Is("git", "branch") == cli.Yes && r.Has("-d", "-D", "--delete") != cli.Yes &&
		r.Has("-f", "--force", "-m", "-M", "--move", "-c", "-C", "--copy").Possible()
}

func movesOther(r cli.Result) bool { return !headOnly(r) }

// commits reports a git command that may make a commit or move a branch. pull commits unless it only fast-forwards,
// and commit-tree is left out, since it only writes an object that update-ref and the like must still move a branch onto
func commits(r cli.Result, s string) bool {
	makes := slices.Contains([]string{"commit", "update-ref", "merge", "revert", "cherry-pick", "am", "rebase", "subtree", "fast-import"}, s) ||
		(s == "pull" && r.Has("--ff-only") != cli.Yes) || ((s == "pull" || s == "fetch") && movesLocalBranch(r)) || movesBranch(r)
	backsOut := slices.Contains([]string{"merge", "revert", "cherry-pick", "am", "rebase"}, s) && backOutOnly(r)
	return makes && !backsOut && !(s == "commit" && gitDryRun(r) == cli.Yes) && noCommit(r) != cli.Yes
}

// backOutOnly reports a subcommand given one back-out option and nothing else, so an option's value is never read as one
func backOutOnly(r cli.Result) bool {
	return len(shell.SubOpts(r)) == 1 && len(r.Operands) == 0 && r.Has("--abort", "--quit", "--edit-todo", "--show-current-patch") == cli.Yes
}

// noCommit reports a cherry-pick or revert that only applies its change to the index and working tree
func noCommit(r cli.Result) cli.Match {
	if r.Is("git", "cherry-pick") != cli.Yes && r.Is("git", "revert") != cli.Yes {
		return cli.No
	}
	return r.Has("-n", "--no-commit")
}

// headOnly reports a commit command that moves only the checked-out branch.
// a rebase moves another branch when it names one after the upstream
func headOnly(r cli.Result) bool {
	switch shell.At(shell.GitSub(r), 0) {
	case "commit", "merge", "cherry-pick", "revert", "am":
		return true
	case "pull":
		return !movesLocalBranch(r)
	// an unknown option may take a word as its value, so the operands are not certain
	case "rebase":
		return len(r.Unknown()) == 0 && len(r.Operands) <= 1
	}
	return false
}
