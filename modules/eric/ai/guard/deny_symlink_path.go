package main

import (
	"agent-guard/internal/workspace"
)

// steer the agent to the real repo path of a nix-managed dotfile symlink, and block a write through a link
// anywhere along the path that lands outside the approved roots.
// a silent rewrite would desync Claude's read tracking, since Read stays on the link and Write moves to the target
func denySymlinkPath(h *hook) decision {
	f := h.str("file_path")
	if f == "" {
		return decision{}
	}
	if real := workspace.Real(f); workspace.IsLink(f) && real != "" && real != f && workspace.Under(real, approvedRoots()...) {
		return deny("That path is a symlink into a nix-managed repo. Read and edit the real path instead: " + real)
	}
	if h.toolName == "Read" {
		return decision{}
	}
	if real := leavesManaged(f); real != "" {
		return deny(leavesReason(real))
	}
	return decision{}
}
