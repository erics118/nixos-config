package main

import (
	"maps"
	"slices"
	"strings"

	"agent-guard/internal/cli"
	"agent-guard/internal/shell"
)

// gate agent pushes on `git config eric-agent.push`: off (default), ask, or on. eric-agent-scratch- branches are never pushed
func blockAgentPush(h *hook) decision {
	if d := h.configOverride(); d.kind != allow {
		return d
	}
	repos, d := h.gateRepos(func(r cli.Result, s string) bool {
		pushes := s == "push" || s == "send-pack" || ((s == "subtree" || s == "lfs") && slices.Contains(r.Operands, "push"))
		return pushes && !(s == "push" && gitDryRun(r) == cli.Yes)
	})
	if d.kind != allow {
		return d
	}
	// eric-agent-scratch- branches are throwaway, so they never leave the machine, whatever the setting.
	// a push names its remote, unless --repo does, then the refspecs it pushes
	pushesAgentScratch := h.anyCall(func(c shell.Call) bool {
		r, ok := c.Git()
		if !ok || r.Is("git", "push") != cli.Yes {
			return false
		}
		refspecs := r.Operands
		if r.Has("--repo") == cli.No {
			refspecs = refspecs[min(1, len(refspecs)):]
		}
		return slices.ContainsFunc(refspecs, func(w string) bool { return strings.Contains(w, agentScratch) })
	})
	if pushesAgentScratch || slices.ContainsFunc(slices.Collect(maps.Keys(repos)), onAgentScratchBranch) {
		return deny("eric-agent-scratch- branches are throwaway and never pushed. Tell the user what to push from a real branch.")
	}
	return gate("push", repos, nil,
		"Agent pushes are off in this repo. Tell the user the work is ready so they push it.",
		"Agent pushes need approval in this repo. Approve this push, or push it yourself.")
}
