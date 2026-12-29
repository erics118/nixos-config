package main

import (
	"maps"
	"regexp"
	"slices"
	"strings"

	"agent-guard/internal/cli"
	"agent-guard/internal/shell"
	"agent-guard/internal/workspace"
)

// gate agent pushes on `git config eric-agent.push`: off (default), ask, branch (only branches other than main or master),
// or on. agent- branches are never pushed. a call before the push that can move HEAD in its repo denies,
// since which branch is sent can follow HEAD, which the gate reads before the command runs
func blockAgentPush(h *hook) decision {
	if d := h.configOverride(); d.kind != allow {
		return d
	}
	repos, moved, d := h.gateRepos(func(_ shell.Call, r cli.Result, s string) bool {
		pushes := s == "push" || s == "send-pack" || ((s == "subtree" || s == "lfs") && slices.Contains(r.Operands, "push"))
		return pushes && !(s == "push" && gitDryRun(r) == cli.Yes)
	})
	if d.kind != allow {
		return d
	}
	// which branch a push sends, and whether it is a scratch branch, can follow HEAD in every mode
	if len(moved) > 0 {
		return deny(headMovedMsg)
	}
	pushesAgentScratch := h.anyCall(func(c shell.Call) bool {
		r, ok := c.Git()
		if !ok || r.Is("git", "push") != cli.Yes {
			return false
		}
		return slices.ContainsFunc(pushRefspecs(r), namesAgentScratch)
	})
	if pushesAgentScratch || slices.ContainsFunc(slices.Collect(maps.Keys(repos)), onAgentScratchBranch) {
		return deny("agent- branches are throwaway and never pushed. Tell the user what to push from a real branch.")
	}
	return gate("push", repos, pushesFeatureBranches,
		"Agent pushes are off in this repo. Tell the user the work is ready so they push it.",
		"Agent pushes need approval in this repo. Approve this push, or push it yourself.")
}

const (
	pushRefsUnknownMsg = "Agent pushes are allowed only for branches other than main or master in this repo, and the guard cannot tell which refs this push updates. Push one local branch by name, as in git push origin <branch>, or tell the user what to push."
	pushMainMsg        = "Agent pushes are allowed only for branches other than main or master in this repo. Tell the user the work is ready so they push it."
)

// pushRefspecs is the refspecs a git push names: its operands past the remote, unless --repo names the remote
func pushRefspecs(r cli.Result) []string {
	if r.Has("--repo") == cli.No {
		return r.Operands[min(1, len(r.Operands)):]
	}
	return r.Operands
}

// namesAgentScratch reports a refspec whose source or destination is a branch that starts with the agent's prefix
func namesAgentScratch(spec string) bool {
	return slices.ContainsFunc(strings.Split(strings.TrimPrefix(spec, "+"), ":"), func(ref string) bool {
		return strings.HasPrefix(strings.TrimPrefix(strings.TrimPrefix(ref, "refs/"), "heads/"), agentScratch)
	})
}

// pushesFeatureBranches is branch mode: every ref a push updates must be a branch other than main or master.
// a tag counts as not a branch, since a tag marks a release, which is the user's call like a push to main
func pushesFeatureBranches(dir string, cmds []cli.Result) decision {
	for _, r := range cmds {
		branches, ok := pushedBranches(dir, r)
		if !ok {
			return deny(pushRefsUnknownMsg)
		}
		if slices.ContainsFunc(branches, isMainBranch) {
			return deny(pushMainMsg)
		}
	}
	return decision{}
}

// the settings that reroute where a push's refspecs go, or add refs to it
var pushRouting = regexp.MustCompile(`^(push|remote|branch)\.`)

// pushedBranches is the remote branches a git push updates, and false when that may include a ref other than a branch,
// a deletion, or refs the guard cannot list: another push command, --all, --mirror, tags, a glob, an unknown option,
// a push, remote, or branch setting given for this command, a mirror remote, or push.followTags
func pushedBranches(dir string, r cli.Result) ([]string, bool) {
	if r.Is("git", "push") != cli.Yes || len(r.Unknown()) > 0 ||
		r.Has("--all", "--branches", "--mirror", "--tags", "--follow-tags", "-d", "--delete", "--prune").Possible() ||
		slices.ContainsFunc(shell.Settings(r), func(s shell.GitSetting) bool { return pushRouting.MatchString(s.Key) }) ||
		workspace.GitOut(dir, "config", "--type=bool", "--get", "push.followTags") == "true" ||
		slices.Contains(strings.Fields(workspace.GitOut(dir, "config", "--type=bool", "--get-regexp", `^remote\..*\.mirror$`)), "true") {
		return nil, false
	}
	refspecs := pushRefspecs(r)
	remote := shell.At(r.Operands, 0)
	if v, m := r.Value("--repo"); m != cli.No {
		remote = v
	}
	// a refspec with no colon goes where remote.<name>.push maps it, or to branch.<name>.merge under push.default upstream
	remoteMaps := workspace.GitOut(dir, "config", "--get-all", "remote."+remote+".push") != ""
	upstream := workspace.GitOut(dir, "config", "--get", "push.default") == "upstream"
	// with no refspec, push.default simple or current pushes the checked-out branch to the same name,
	// unless a remote.<name>.push refspec says otherwise
	if len(refspecs) == 0 {
		mode := workspace.GitOut(dir, "config", "--get", "push.default")
		remoteRefspecs := workspace.GitOut(dir, "config", "--get-regexp", `^remote\..*\.push$`)
		b := currentBranch(dir)
		return []string{b}, b != "" && remoteRefspecs == "" && (mode == "" || mode == "simple" || mode == "current")
	}
	var out []string
	for _, spec := range refspecs {
		src, dst, named := strings.Cut(strings.TrimPrefix(spec, "+"), ":")
		written := dst
		if !named {
			written = src
		}
		// the source must be HEAD on a branch or a local branch, so a bare destination names a branch too
		if src == "HEAD" || src == "@" {
			src = currentBranch(dir)
		} else if src = strings.TrimPrefix(src, "refs/heads/"); workspace.GitOut(dir, "rev-parse", "--verify", "-q", "refs/heads/"+src) == "" {
			src = ""
		}
		if !named && (remoteMaps || (upstream && workspace.GitOut(dir, "config", "--get", "branch."+src+".merge") != "refs/heads/"+src)) {
			return nil, false
		}
		if !named {
			dst = src
		}
		// git reads a destination of heads/<name> as refs/heads/<name>
		dst = strings.TrimPrefix(strings.TrimPrefix(dst, "refs/heads/"), "heads/")
		if src == "" || dst == "" || strings.Contains(spec, "*") || strings.HasPrefix(dst, "refs/") || strings.HasPrefix(dst, "tags/") {
			return nil, false
		}
		// git sends an unqualified destination to the remote ref of that name, which may be a tag.
		// tags are fetched by default, so a local tag of that name stands for the remote one
		if written == dst && workspace.GitOut(dir, "rev-parse", "--verify", "-q", "refs/tags/"+dst) != "" {
			return nil, false
		}
		out = append(out, dst)
	}
	return out, true
}
