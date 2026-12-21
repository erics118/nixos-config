package main

import "slices"

// tools are Claude Code's tool names, which pi and Codex calls arrive under too
type meta struct {
	name  string
	tools []string
}

// info lets pick and toolsOf take either check kind
func (m meta) info() meta { return m }

type preCheck struct {
	meta
	run func(*hook) decision
}

// a post check returns a warning for the model, or ""
type postCheck struct {
	meta
	run func(*hook) string
}

var (
	shellTools = []string{"Bash", "Monitor"}
	fileTools  = []string{"Write", "Edit"}
)

// preChecks run in this order, which checkOnce combines
var preChecks = []preCheck{
	{meta{"deny-symlink-path", []string{"Read", "Write", "Edit"}}, denySymlinkPath},
	{meta{"load-repo-instructions", []string{"Read", "Write", "Edit"}}, loadRepoInstructions},
	{meta{"note-durable-write", fileTools}, noteDurableWrite},
	{meta{"git-add-before-nix", shellTools}, gitAddBeforeNix},
	{meta{"strip-claude-attribution", shellTools}, stripClaudeAttribution},
	{meta{"block-global-search", shellTools}, blockGlobalSearch},
	{meta{"block-unresolved-write", shellTools}, blockUnresolvedWrite},
	{meta{"block-symlink-clobber", shellTools}, blockSymlinkClobber},
	{meta{"ask-dangerous-git", shellTools}, askDangerousGit},
	{meta{"ask-defaults-write", shellTools}, askDefaultsWrite},
	{meta{"ask-system-switch", shellTools}, askSystemSwitch},
	{meta{"ask-job-send", shellTools}, askJobSend},
	{meta{"block-agent-commit", shellTools}, blockAgentCommit},
	{meta{"block-commit-style", shellTools}, blockCommitStyle},
	{meta{"block-agent-push", shellTools}, blockAgentPush},
	{meta{"block-gh-write", shellTools}, blockGhWrite},
	{meta{"block-gh-short-sha", shellTools}, blockGhShortSHA},
	{meta{"block-smart-punct", append(slices.Clone(shellTools), fileTools...)}, blockSmartPunct},
	{meta{"block-git-config-edit", append(slices.Clone(shellTools), fileTools...)}, blockGitConfigEdit},
	{meta{"block-hook-bypass", append(slices.Clone(shellTools), fileTools...)}, blockHookBypass},
	{meta{"block-eric-top", append(slices.Clone(shellTools), fileTools...)}, blockEricTop},
	{meta{"block-scratchpad", append(slices.Clone(shellTools), fileTools...)}, blockScratchpad},
	{meta{"block-shell-edit", shellTools}, blockShellEdit},
	{meta{"block-sudo-probe", shellTools}, blockSudoProbe},
	{meta{"block-exec-flags", shellTools}, blockExecFlags},
	{meta{"block-rm", shellTools}, blockRm},
	{meta{"block-mux-kill", shellTools}, blockMuxKill},
	{meta{"block-worktree", shellTools}, blockWorktree},
	{meta{"block-agent-worktree", []string{"Agent"}}, blockAgentWorktree},
	{meta{"block-direnv-exec", shellTools}, blockDirenvExec},
	{meta{"warn-nix-shell-installed", shellTools}, warnNixShellInstalled},
	{meta{"block-write-tracked", []string{"Write"}}, blockWriteTracked},
	{meta{"block-browser-url", []string{"mcp__claude-in-chrome__navigate", "mcp__claude-in-chrome__browser_batch"}}, blockBrowserURL},
	{meta{"block-unasked-artifact", artifactTools}, blockUnaskedArtifact},
}

var postChecks = []postCheck{
	{meta{"treefmt-on-edit", fileTools}, treefmtOnEdit},
	{meta{"warn-comment-block", fileTools}, warnCommentBlock},
}

// the hook matchers must name every tool this returns
func toolsOf[C interface{ info() meta }](checks []C) []string {
	var tools []string
	for _, c := range checks {
		tools = append(tools, c.info().tools...)
	}
	slices.Sort(tools)
	return slices.Compact(tools)
}

// pick returns the checks named, in that order, or every check that runs on tool when none are
func pick[C interface{ info() meta }](checks []C, tool string, names []string) (picked []C, missing string) {
	if len(names) == 0 {
		for _, c := range checks {
			if slices.Contains(c.info().tools, tool) {
				picked = append(picked, c)
			}
		}
		return picked, ""
	}
	for _, n := range names {
		i := slices.IndexFunc(checks, func(c C) bool { return c.info().name == n })
		if i < 0 {
			return nil, n
		}
		picked = append(picked, checks[i])
	}
	return picked, ""
}
