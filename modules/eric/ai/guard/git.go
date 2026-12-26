package main

import (
	"cmp"
	"maps"
	"os"
	"path"
	"slices"
	"strings"

	"agent-guard/internal/cli"
	"agent-guard/internal/shell"
	"agent-guard/internal/workspace"
)

// path.Match patterns
var gitEnv = []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY",
	"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_NAMESPACE", "GIT_CONFIG*"}

// configOverride denies what can point git at a repo or config the gates do not read: an assignment anywhere in the
// command to a gitEnv variable, or to XDG_CONFIG_HOME or HOME in a command that runs git.
// an inline alias or include is block-git-config-edit's, with the other keys only the user sets
func (h *hook) configOverride() decision {
	if h.anyCall(func(c shell.Call) bool {
		return slices.ContainsFunc(c.Env, func(kv string) bool {
			name, _, _ := strings.Cut(kv, "=")
			return slices.ContainsFunc(gitEnv, func(p string) bool { ok, _ := path.Match(p, name); return ok }) ||
				((name == "XDG_CONFIG_HOME" || name == "HOME") && h.runs("git"))
		})
	}) {
		return deny("Agents never set " + strings.Join(gitEnv, ", ") + ", XDG_CONFIG_HOME, or HOME around git. Name the repo with git -C, and pass a config value with git -c key=value.")
	}
	return decision{}
}

// gitDryRun reports a --dry-run, or push -n, that git reads as an option, not as a path or another option's value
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
// branch setting. any other setting, unset or off included, denies with off, and so does a folder with none to read yet
func gate(key string, repos map[string][]cli.Result, branch func(dir string, cmds []cli.Result) decision, off, approve string) decision {
	asks := false
	for _, dir := range slices.Sorted(maps.Keys(repos)) {
		if !workspace.Exists(dir) {
			return deny("A git commit or push here runs in " + dir + ", which does not exist yet, so the guard cannot read that repo's setting. Create the folder in its own step first.")
		}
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

const headMovedMsg = "A command before this commit or push can move HEAD in the same repo (switch, checkout, rebase, bisect, symbolic-ref, or stash branch), and the guard reads HEAD before the command runs. Run the switch as its own step, then commit or push."

// gateRepos maps each repo where a git command match reports runs to those commands, and denies a repo it cannot tell.
// moved marks each repo where a call before one of those commands can move HEAD, which the gates read before the
// command runs. help is never gated, and a subcommand the spec does not know (subtree when not installed) always is
func (h *hook) gateRepos(match func(c shell.Call, r cli.Result, sub string) bool) (repos map[string][]cli.Result, moved map[string]bool, d decision) {
	repos, moved = map[string][]cli.Result{}, map[string]bool{}
	// a git alias's shell code is listed last but runs where the alias does, so its movers count as earlier
	var movers []string
	for _, c := range h.calls {
		if r, ok := c.Git(); ok && c.FromAlias && movesHead(r) {
			movers = append(movers, moverRepo(c))
		}
	}
	for _, c := range h.calls {
		r, ok := c.Git()
		if !ok || r.Help() {
			continue
		}
		if sub := shell.GitSub(r); (len(sub) == 0 && r.Resolved) || (len(sub) > 0 && !match(c, r, sub[0])) {
			if movesHead(r) {
				movers = append(movers, moverRepo(c))
			}
			continue
		}
		if c.GitElsewhere() {
			return nil, nil, deny("A git commit or push here names its repo with --git-dir, --work-tree, core.worktree, or find -execdir, which the guard does not follow. Name the repo with git -C or cd.")
		}
		d := c.Repo()
		if d == "" {
			return nil, nil, deny("A git commit or push here runs in a repo the guard cannot tell, from a shell variable, a command substitution, or a cd in a branch, so it cannot read that repo's setting. Name the repo with a literal path in git -C or cd.")
		}
		if slices.Contains(movers, "") || slices.Contains(movers, repoTop(d)) {
			moved[d] = true
		}
		repos[d] = append(repos[d], r)
		if movesHead(r) {
			movers = append(movers, moverRepo(c))
		}
	}
	return repos, moved, decision{}
}

// repoTop is the top of the repo dir is in, so two folders of one repo compare equal, or dir when git cannot tell
func repoTop(dir string) string {
	return cmp.Or(workspace.GitOut(dir, "rev-parse", "--show-toplevel"), dir)
}

// moverRepo is the top of the repo a HEAD mover runs in, or "" for one the guard cannot tell, which counts as every repo
func moverRepo(c shell.Call) string {
	if d := c.Repo(); d != "" && !c.GitElsewhere() {
		return repoTop(d)
	}
	return ""
}

// movesHead reports a git command that can point HEAD at another branch: switch, bisect, stash branch,
// symbolic-ref setting or deleting HEAD, a checkout that is not of paths, or a rebase that names its branch
func movesHead(r cli.Result) bool {
	ops := r.Operands
	switch shell.At(shell.GitSub(r), 0) {
	case "switch", "bisect":
		return true
	case "stash":
		return shell.At(shell.GitSub(r), 1) == "branch"
	case "symbolic-ref":
		return shell.At(ops, 0) == "HEAD" && (len(ops) > 1 || r.Has("-d", "--delete").Possible())
	// an unknown option may take a word as its value, so the operands are not certain
	case "checkout":
		paths := len(r.Pathspecs) > 0 || len(ops) > 1 || slices.Equal(ops, []string{"."})
		return !paths || len(r.Unknown()) > 0
	case "rebase":
		return len(r.Unknown()) > 0 || len(ops) > 1 || (len(ops) > 0 && r.Has("--root").Possible())
	}
	return false
}

// "" when HEAD is detached
func currentBranch(dir string) string {
	return workspace.GitOut(dir, "symbolic-ref", "--short", "-q", "HEAD")
}

// the branches only the user commits or pushes to in branch mode
func isMainBranch(b string) bool { return b == "main" || b == "master" }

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

// a linked worktree has its own git dir, apart from the repo's common one
func linkedWorktree(dir string) bool {
	gitDir, common, ok := strings.Cut(workspace.GitOut(dir, "rev-parse", "--path-format=absolute", "--git-dir", "--git-common-dir"), "\n")
	return ok && gitDir != common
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
