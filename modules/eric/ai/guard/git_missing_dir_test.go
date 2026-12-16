package main

import (
	"strings"
	"testing"
)

// a folder that does not exist yet has no setting to read, so the denial says that and not that commits are off
func TestGateNamesMissingFolder(t *testing.T) {
	f := newFixture(t)
	f.git(".", "config", "eric-agent.commit", "on")
	f.git(".", "config", "eric-agent.push", "on")
	for check, cmds := range map[string][]string{
		"block-agent-commit": {"git -C gone commit -m x", "git worktree add -b x gone && cd gone && git cherry-pick HEAD"},
		"block-agent-push":   {"git -C gone push", "S=.eric/scratch/eric-agent-scratch-x/d; git init $S && git -C $S push"},
	} {
		for _, cmd := range cmds {
			in := map[string]any{"cwd": f.repo, "tool_name": "Bash", "tool_input": map[string]any{"command": cmd}}
			o := runPreHook(t, "claude", in, check)
			if o.kind != "deny" || !strings.Contains(o.reason, "does not exist") || strings.Contains(o.reason, "are off") {
				t.Errorf("%s %q: got %q (%s), want a denial that says the folder does not exist", check, cmd, o.kind, o.reason)
			}
		}
	}
}
