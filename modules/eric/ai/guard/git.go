package main

import (
	"cmp"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"

	"agent-guard/internal/cli"
	"agent-guard/internal/shell"
	"agent-guard/internal/workspace"
)

// variables that point git at another repo, index, object store, or config
var gitEnv = regexp.MustCompile(`^GIT_(CONFIG[A-Z0-9_]*|DIR|WORK_TREE|COMMON_DIR|INDEX_FILE|OBJECT_DIRECTORY|ALTERNATE_OBJECT_DIRECTORIES|NAMESPACE)$`)

// configOverride denies what can point git at a repo or config the gates do not read: an assignment anywhere in the
// command to a gitEnv variable, or to XDG_CONFIG_HOME or HOME in a command that runs git.
// an inline alias or include is block-git-config-edit's, with the other keys only the user sets
func (h *hook) configOverride() decision {
	if h.anyCall(func(c shell.Call) bool {
		return slices.ContainsFunc(c.Env, func(kv string) bool {
			name, _, _ := strings.Cut(kv, "=")
			return gitEnv.MatchString(name) || ((name == "XDG_CONFIG_HOME" || name == "HOME") && h.runs("git"))
		})
	}) {
		return deny("Agents never set GIT_DIR, GIT_WORK_TREE, GIT_COMMON_DIR, GIT_INDEX_FILE, GIT_CONFIG*, XDG_CONFIG_HOME, or HOME around git. Name the repo with git -C, and pass a config value with git -c key=value.")
	}
	return decision{}
}

// gitDryRun reports a --dry-run, or push -n, that git reads as an option.
// after -- it is a path, and after an option that takes a value it is that value, such as a -m message
func gitDryRun(r cli.Result) cli.Match {
	if m := r.Has("--dry-run"); m.Possible() {
		return m
	}
	if r.Is("git", "push") == cli.Yes {
		return r.Has("-n")
	}
	return cli.No
}

// agents name their throwaway branches, sessions, and panes with this prefix
const agentScratch = "eric-agent-scratch-"

// gate reads eric-agent.<key> in each repo: on allows, ask asks for approval, and branch, when given, decides the
// branch setting. any other setting, unset or off included, denies with off
func gate(key string, repos map[string][]cli.Result, branch func(dir string, cmds []cli.Result) decision, off, approve string) decision {
	asks := false
	for _, dir := range slices.Sorted(maps.Keys(repos)) {
		switch mode := workspace.GitOut(dir, "config", "--get", "eric-agent."+key); {
		case mode == "on":
		case mode == "ask":
			asks = true
		case mode == "branch" && branch != nil:
			if d := branch(dir, repos[dir]); d.kind != allow {
				return d
			}
		default:
			return deny(off)
		}
	}
	if asks {
		return ask(approve)
	}
	return decision{}
}

// gateRepos maps each repo where a git command match reports runs to those commands, and denies a repo it cannot tell.
// help is never gated, and a subcommand the spec does not know (subtree when not installed) always is
func (h *hook) gateRepos(match func(r cli.Result, sub string) bool) (map[string][]cli.Result, decision) {
	repos := map[string][]cli.Result{}
	for _, c := range h.calls {
		r, ok := c.Git()
		if !ok || r.Help() {
			continue
		}
		if sub := shell.GitSub(r); (len(sub) == 0 && r.Resolved) || (len(sub) > 0 && !match(r, sub[0])) {
			continue
		}
		if c.GitElsewhere() {
			return nil, deny("A git commit or push here names its repo with --git-dir, --work-tree, core.worktree, or find -execdir, which the guard does not follow. Name the repo with git -C or cd.")
		}
		d := c.Repo()
		if d == "" {
			return nil, deny("A git commit or push here runs in a repo the guard cannot tell, from a shell variable, a command substitution, or a cd in a branch, so it cannot read that repo's setting. Name the repo with a literal path in git -C or cd.")
		}
		repos[d] = append(repos[d], r)
	}
	return repos, decision{}
}

// currentBranch is the branch checked out in dir, or "" when HEAD is detached
func currentBranch(dir string) string {
	return workspace.GitOut(dir, "symbolic-ref", "--short", "-q", "HEAD")
}

// onAgentScratchBranch reports a repo on an eric-agent-scratch- branch.
// mid-rebase HEAD is detached, so the branch being rebased comes from the rebase's head-name file
func onAgentScratchBranch(dir string) bool {
	branch := currentBranch(dir)
	for _, p := range []string{"rebase-merge/head-name", "rebase-apply/head-name"} {
		if branch != "" {
			break
		}
		if b, err := os.ReadFile(workspace.GitOut(dir, "rev-parse", "--path-format=absolute", "--git-path", p)); err == nil {
			branch = strings.TrimPrefix(strings.TrimSpace(string(b)), "refs/heads/")
		}
	}
	return strings.HasPrefix(branch, agentScratch)
}

func isCommit(c shell.Call) bool {
	r, ok := c.Git()
	return ok && r.Is("git", "commit") == cli.Yes
}

// commitMessages is the byte ranges in the command of each git commit's message: the word that holds a -m
// or --message value, and the heredoc that -F - reads. only top-level calls keep their positions,
// so a commit in a bash -c script or behind an alias is left alone
func (h *hook) commitMessages() [][2]int {
	var spans [][2]int
	for _, c := range h.calls {
		if c.Spans == nil || !isCommit(c) {
			continue
		}
		r, _ := c.Git()
		for _, o := range shell.SubOpts(r) {
			switch {
			case o.Is("-m", "--message"):
				spans = append(spans, c.Spans[o.Last])
			case o.Is("-F", "--file"):
				if slices.Equal(o.Values, []string{"-"}) {
					for _, r := range c.Redirs {
						if r.HdocSpan != nil {
							spans = append(spans, *r.HdocSpan)
						}
					}
				}
			}
		}
	}
	// a word that splits into several fields gives each the same range
	slices.SortFunc(spans, func(a, b [2]int) int { return cmp.Compare(a[0], b[0]) })
	return slices.Compact(spans)
}
