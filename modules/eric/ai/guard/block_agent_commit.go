package main

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"agent-guard/internal/cli"
	"agent-guard/internal/shell"
	"agent-guard/internal/workspace"
)

// gate agent commits on `git config eric-agent.commit`: off (default), ask, on, or branch, which allows only commands
// that move the checked-out branch, not main or master. commits inNewRepo, or that move only an eric-agent-scratch-
// branch, need no setting. both branch rules read HEAD first, so a call before the commit that can move it denies
func blockAgentCommit(h *hook) decision {
	if d := h.configOverride(); d.kind != allow {
		return d
	}
	deleted := h.deletedBranches()
	repos, moved, d := h.gateRepos(func(c shell.Call, r cli.Result, s string) bool {
		return (commits(r, s) || recreates(r, deleted)) && !h.inNewRepo(c)
	})
	if d.kind != allow {
		return d
	}
	for dir, cmds := range repos {
		if slices.ContainsFunc(cmds, movesOther) || !onAgentScratchBranch(dir) {
			continue
		}
		if moved[dir] {
			return deny(headMovedMsg)
		}
		delete(repos, dir)
	}
	branchMode := func(dir string, cmds []cli.Result) decision {
		if moved[dir] {
			return deny(headMovedMsg)
		}
		if slices.ContainsFunc(cmds, movesOther) {
			return deny("This command can move a branch other than the checked-out one, which agent commits on a feature branch do not allow in this repo. Tell the user what to run.")
		}
		if b := currentBranch(dir); b == "" || isMainBranch(b) {
			return deny("Agent commits are allowed only on a feature branch in this repo. Create one, or tell the user the work is ready.")
		}
		return decision{}
	}
	return gate("commit", repos, branchMode,
		"Agent commits are off in this repo. Tell the user the work is ready so they commit it.",
		"Agent commits need approval in this repo. Approve this commit, or deny it and commit yourself.")
}

// inNewRepo reports a call that can only run in a repo the command makes in a scratch folder. were the
// init, clone, or cd before it to fail, a commit would land in the repo around it, so && must join them.
// git -C needs no &&, since it runs nothing in a folder that is not there
func (h *hook) inNewRepo(c shell.Call) bool {
	return !c.GitElsewhere() && slices.ContainsFunc(h.calls, func(m shell.Call) bool {
		p := newScratchRepo(m)
		if p == "" || !workspace.Under(c.Repo(), p) {
			return false
		}
		if c.NamesRepo() {
			return c.After(m) || !h.makesFolder(p)
		}
		return c.After(m) && c.SureDir()
	})
}

// a path in a folder named as new-scratch.sh names one, .eric/scratch/<YYYY-MM-DD>-<topic>
var inScratchFolder = regexp.MustCompile(`/\.eric/scratch/\d{4}-\d{2}-\d{2}-`)

// newScratchRepo is the new folder in a scratch folder that a git init or clone makes, or "".
// a new folder made any other way belongs to the repo around it, or is a worktree of a real one
func newScratchRepo(c shell.Call) string {
	r, _ := c.Git()
	var dir string
	switch {
	case r.Is("git", "init") == cli.Yes:
		dir = shell.At(r.Operands, 0)
	case r.Is("git", "clone") == cli.Yes && len(r.Operands) > 1:
		dir = r.Operands[1]
	default:
		return ""
	}
	p := shell.ResolveIn(c.Repo(), dir)
	if !inScratchFolder.MatchString(p) || workspace.Exists(p) {
		return ""
	}
	return p
}

// makesFolder reports a command that makes folder p some other way, with mkdir or new-scratch.sh
func (h *hook) makesFolder(p string) bool {
	return filepath.Base(p) == shell.ScratchMark || slices.ContainsFunc(h.written(), func(w write) bool {
		return w.Creates && slices.ContainsFunc(w.paths, func(made string) bool { return workspace.Under(made, p) })
	})
}

// a refspec whose destination, after the colon, is a local branch: refs/heads/<name>, heads/<name>, or a bare name
var localRefspec = regexp.MustCompile(`:(refs/heads/|heads/|[^/]*$)`)

// deletedBranches is the names a git branch -d or -D in the command deletes
func (h *hook) deletedBranches() []string {
	var out []string
	for _, c := range h.calls {
		if r, ok := c.Git(); ok && r.Is("git", "branch") != cli.No && r.Has("-d", "-D", "--delete").Possible() {
			out = append(out, r.Operands...)
		}
	}
	return out
}

// recreates reports a git branch that creates main, master, or a branch the command deletes, which moves that name
// to a new commit as a force-move would
func recreates(r cli.Result, deleted []string) bool {
	if r.Is("git", "branch") != cli.Yes || r.Has("-d", "-D", "--delete").Possible() || len(r.Operands) == 0 {
		return false
	}
	name := r.Operands[0]
	return isMainBranch(name) || slices.Contains(deleted, name)
}

// pullsLocal reports a pull from . or a path, which can fast-forward onto any local branch, as a merge would
func pullsLocal(r cli.Result) bool {
	from := shell.At(r.Operands, 0)
	return from == "." || strings.HasPrefix(from, "/") || strings.HasPrefix(from, "./") || strings.HasPrefix(from, "../") ||
		strings.HasPrefix(from, "~") || strings.HasPrefix(from, "file:")
}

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

// commits reports a git command that may make a commit or move a branch. pull commits unless it only fast-forwards
// from a remote, and commit-tree is left out, since it only writes an object that update-ref and the like must still
// move a branch onto. worktree add -B and symbolic-ref on a branch move one too
func commits(r cli.Result, s string) bool {
	makes := slices.Contains([]string{"commit", "update-ref", "merge", "revert", "cherry-pick", "am", "rebase", "subtree", "fast-import"}, s) ||
		(s == "pull" && (r.Has("--ff-only") != cli.Yes || pullsLocal(r))) || ((s == "pull" || s == "fetch") && movesLocalBranch(r)) ||
		movesBranch(r) || (r.Is("git", "worktree", "add") != cli.No && r.Has("-B").Possible()) ||
		(s == "symbolic-ref" && len(r.Operands) > 1 && r.Operands[0] != "HEAD")
	backsOut := slices.Contains([]string{"merge", "revert", "cherry-pick", "am", "rebase"}, s) && backOutOnly(r)
	return makes && !backsOut && !(s == "commit" && gitDryRun(r) == cli.Yes) && noCommit(r) != cli.Yes
}

// backOutOnly reports a subcommand given one back-out option and nothing else, so an option's value is never read as one
func backOutOnly(r cli.Result) bool {
	return len(shell.SubOpts(r)) == 1 && len(r.Operands) == 0 && r.Has("--abort", "--quit", "--edit-todo", "--show-current-patch") == cli.Yes
}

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
