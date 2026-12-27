package main

import "testing"

// a repo with git config eric-agent.autonomous on never asks. any other value, unset included, keeps the ask
func TestAutonomousRepoDoesNotAsk(t *testing.T) {
	f := newFixture(t)
	run := func(cmd string) outcome {
		in := map[string]any{"cwd": f.repo, "tool_name": "Bash", "tool_input": map[string]any{"command": cmd}}
		return runPreHook(t, "claude", in, "ask-dangerous-git")
	}
	cmds := []string{"git reset --hard", "git checkout -- tracked.txt", "git stash drop", "git branch -D feature", "git rebase main"}
	for _, mode := range []string{"", "off", "ask", "yes"} {
		if mode != "" {
			f.git(".", "config", "eric-agent.autonomous", mode)
		}
		for _, cmd := range cmds {
			if o := run(cmd); o.kind != "ask" {
				t.Errorf("autonomous=%q %q: got %q, want ask", mode, cmd, o.kind)
			}
		}
	}
	f.git(".", "config", "eric-agent.autonomous", "on")
	for _, cmd := range cmds {
		if o := run(cmd); !o.empty {
			t.Errorf("autonomous=on %q: got %q (%s), want allow", cmd, o.kind, o.reason)
		}
	}
	// the setting covers only its own repo, so a command that also touches another repo asks
	f.git(".", "init", "-q", "other")
	for _, cmd := range []string{"git -C other reset --hard", "git reset --hard && git -C other reset --hard",
		"cd other && git reset --hard", "git --git-dir=other/.git --work-tree=other reset --hard", `git -C "$d" reset --hard`,
		"GIT_DIR=other/.git git reset --hard"} {
		if o := run(cmd); o.kind != "ask" {
			t.Errorf("autonomous=on %q: got %q, want ask", cmd, o.kind)
		}
	}
	// a linked worktree shares its repo's git config
	f.git(".", "worktree", "add", "-q", "-b", "wt", "wt")
	for _, cmd := range []string{
		"git -C wt reset --hard",
		"cd wt && git reset --hard",
		"cd " + f.repo + "/wt && D=" + f.repo + "/out; git diff tracked.txt > $D/a.patch && git checkout -- tracked.txt && " +
			"node --test x.ts > $D/b.log 2>&1; grep -E 'a|b' $D/b.log; git apply $D/a.patch && git diff --stat",
	} {
		if o := run(cmd); !o.empty {
			t.Errorf("autonomous=on in a worktree, %q: got %q (%s), want allow", cmd, o.kind, o.reason)
		}
	}
}

// deleting a scratch branch, or dropping a stash made on one, is task cleanup and never asks
func TestScratchCleanupDoesNotAsk(t *testing.T) {
	f := newFixture(t)
	gitc := func(args ...string) {
		f.git(".", append([]string{"-c", "commit.gpgsign=false", "-c", "user.name=test", "-c", "user.email=test@example.invalid"}, args...)...)
	}
	// stash@{1}: made on the default branch. stash@{0}: made on a scratch branch
	f.write("tracked.txt", "edit on main\n")
	gitc("stash", "push", "-q", "-m", "keep")
	gitc("switch", "-q", "-c", "eric-agent-scratch-p1-verify")
	f.write("tracked.txt", "edit on scratch\n")
	gitc("stash", "push", "-q", "-m", "spike")

	run := func(cmd string) outcome {
		in := map[string]any{"cwd": f.repo, "tool_name": "Bash", "tool_input": map[string]any{"command": cmd}}
		return runPreHook(t, "claude", in, "ask-dangerous-git")
	}
	for _, cmd := range []string{
		"git branch -D eric-agent-scratch-p1-verify",
		"git branch -d -f eric-agent-scratch-a eric-agent-scratch-b",
		"git stash drop",
		"git stash drop stash@{0}",
		"git stash drop 0",
		"git branch -d x && git stash drop stash@{0} && git branch -D eric-agent-scratch-x",
	} {
		if o := run(cmd); !o.empty {
			t.Errorf("%q: got %q (%s), want allow", cmd, o.kind, o.reason)
		}
	}
	// the stash list read is the one in the repo -C names, not the folder the command runs in
	f.git(".", "init", "-q", "other")
	for _, cmd := range []string{
		"git -C other stash drop",
		`git -C "$d" stash drop`,
		"git branch -D eric-agent-scratch-x main",
		"git branch -D feature",
		"git stash drop stash@{1}",
		"git stash drop 1",
		"git stash drop stash@{5}",
		"git stash clear",
		"git stash drop stash@{0} && git branch -D feature",
	} {
		if o := run(cmd); o.kind != "ask" {
			t.Errorf("%q: got %q (%s), want ask", cmd, o.kind, o.reason)
		}
	}
}

// a command that only discards work in a worktree on a scratch branch, or moves only that branch, never asks.
// the branch read is the linked worktree's own, so the main checkout and a worktree on another branch still ask
func TestScratchWorktreeDiscardDoesNotAsk(t *testing.T) {
	f := newFixture(t)
	// a stash made in the main checkout, which every worktree of the repo shares
	f.write("tracked.txt", "edit on main\n")
	f.git(".", "-c", "user.name=test", "-c", "user.email=test@example.invalid", "stash", "push", "-q", "-m", "keep")
	f.git(".", "worktree", "add", "-q", "-b", "eric-agent-scratch-wt", "wt")
	f.git(".", "worktree", "add", "-q", "-b", "feature", "feat")
	f.git(".", "init", "-q", "other")

	run := func(dir, cmd string) outcome {
		in := map[string]any{"cwd": f.repo + "/" + dir, "tool_name": "Bash", "tool_input": map[string]any{"command": cmd}}
		return runPreHook(t, "claude", in, "ask-dangerous-git")
	}
	for _, tc := range []struct{ dir, cmd string }{
		{"wt", "git checkout -- tracked.txt"},
		{"wt", "git checkout tracked.txt"},
		{"wt", "git checkout HEAD -- tracked.txt"},
		{"wt", "git restore tracked.txt"},
		{"wt", "git clean -fd"},
		{"wt", "git reset --hard"},
		{"wt", "git reset --hard main"},
		{"wt", "git checkout -- tracked.txt && git clean -fd && git reset --hard"},
		{".", "git -C wt checkout -- tracked.txt"},
		{".", "git -C " + f.repo + "/wt reset --hard"},
		{".", "cd wt && git reset --hard"},
	} {
		if o := run(tc.dir, tc.cmd); !o.empty {
			t.Errorf("in %q, %q: got %q (%s), want allow", tc.dir, tc.cmd, o.kind, o.reason)
		}
	}
	for _, tc := range []struct{ dir, cmd string }{
		// the stash is the repo's, shared with the main checkout
		{"wt", "git stash drop"},
		{"wt", "git stash clear"},
		// these reset, delete, or leave a branch other than the scratch one
		{"wt", "git checkout -B main"},
		{"wt", "git checkout -f main"},
		{"wt", "git checkout -f -- tracked.txt"},
		{"wt", "git switch -C main"},
		{"wt", "git switch -f main"},
		{"wt", "git branch -D main"},
		{"wt", "git rebase main"},
		{"wt", "git worktree remove --force ../feat"},
		{"wt", "git reflog expire --all"},
		{"wt", "git filter-branch"},
		{"wt", "git replace HEAD main"},
		// another call can switch the worktree off the scratch branch before the discard runs
		{"wt", "git switch feature && git reset --hard"},
		{"wt", "git checkout feature && git checkout -- tracked.txt"},
		{"wt", "git reset --hard && git switch feature"},
		{"wt", "gh pr checkout 1 && git reset --hard"},
		// another repo, or one the guard cannot tell
		{"wt", "git -C ../other reset --hard"},
		{"wt", "git reset --hard && git -C .. reset --hard"},
		{"wt", `git -C "$d" reset --hard`},
		{"wt", "git --git-dir=../other/.git --work-tree=../other reset --hard"},
		{"wt", "GIT_DIR=../other/.git git reset --hard"},
		// were the cd to fail, the reset would run in the main checkout
		{".", "cd wt; git reset --hard"},
		// not on a scratch branch
		{".", "git checkout -- tracked.txt"},
		{".", "git reset --hard"},
		{"feat", "git checkout -- tracked.txt"},
		{"feat", "git restore tracked.txt"},
		{"feat", "git clean -fd"},
	} {
		if o := run(tc.dir, tc.cmd); o.kind != "ask" {
			t.Errorf("in %q, %q: got %q (%s), want ask", tc.dir, tc.cmd, o.kind, o.reason)
		}
	}
}

// the main checkout put on a scratch branch is no worktree, so a discard there still asks
func TestScratchDiscardInMainCheckoutAsks(t *testing.T) {
	f := newFixture(t)
	f.git(".", "switch", "-q", "-c", "eric-agent-scratch-main")
	f.write("tracked.txt", "edit\n")
	for _, cmd := range []string{"git checkout -- .", "git checkout -- tracked.txt", "git restore tracked.txt", "git clean -fd", "git reset --hard"} {
		in := map[string]any{"cwd": f.repo, "tool_name": "Bash", "tool_input": map[string]any{"command": cmd}}
		if o := runPreHook(t, "claude", in, "ask-dangerous-git"); o.kind != "ask" {
			t.Errorf("%q: got %q (%s), want ask", cmd, o.kind, o.reason)
		}
	}
}
