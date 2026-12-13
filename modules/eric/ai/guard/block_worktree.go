package main

import (
	"path/filepath"
	"slices"

	"agent-guard/internal/shell"
	"agent-guard/internal/workspace"
)

// block git worktree add outside .eric/worktrees, where new-worktree.sh makes them, and git worktree remove --force
// unless the worktree has submodules, so git's own refusal of a dirty or locked worktree stands
func blockWorktree(h *hook) decision {
	for _, c := range h.calls {
		r, ok := c.Git()
		sub := shell.GitSub(r)
		if !ok || shell.At(sub, 0) != "worktree" {
			continue
		}
		target := shell.At(r.Operands, 0)
		if target == "" {
			continue
		}
		paths := h.paths(c, target)
		switch shell.At(sub, 1) {
		case "add":
			if !slices.ContainsFunc(paths, func(p string) bool { return workspace.InTree(p, ".eric/worktrees") }) {
				return deny("Make a worktree with ~/.agents/bin/new-worktree.sh <branch> [base], which puts it under the main repo's .eric/worktrees/, then enter it with EnterWorktree.")
			}
		case "remove":
			if r.Has("-f", "--force").Possible() && !slices.ContainsFunc(paths, func(d string) bool { return workspace.Exists(filepath.Join(d, ".gitmodules")) }) {
				return deny("Remove a worktree with plain git worktree remove, which refuses a dirty or locked one. --force is only for a worktree with submodules. Tell the user what blocks the remove.")
			}
		}
	}
	return decision{}
}

// block an Agent call with isolation: worktree, which puts the agent under .claude/worktrees, outside the .eric rules
func blockAgentWorktree(h *hook) decision {
	if h.str("isolation") == "worktree" {
		return deny("Agents never use isolation: worktree. Make the worktree with ~/.agents/bin/new-worktree.sh and give the agent its path in the prompt.")
	}
	return decision{}
}
