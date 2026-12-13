package shell

import (
	"agent-guard/internal/cli"
	"agent-guard/internal/cli/specs"
	"slices"
	"strings"
)

func (c Call) Git() (cli.Result, bool) {
	if c.Program() != "git" {
		return cli.Result{}, false
	}
	if c.git != nil {
		return *c.git, true
	}
	return cli.Resolve(specs.Git, c.Argv), true
}

// shorter than the words name when they are not resolved
func GitSub(r cli.Result) []string {
	if len(r.Path) == 0 {
		return nil
	}
	return r.Path[1:]
}

func subStart(r cli.Result) int {
	if len(r.PathWords) > 1 {
		return r.PathWords[1]
	}
	return r.End
}

func GitWords(r cli.Result) []string {
	if i := subStart(r); i < len(r.Words) {
		return r.Words[i:]
	}
	return nil
}

func gitGlobals(r cli.Result) []cli.Opt {
	return slices.DeleteFunc(slices.Clone(r.Opts), func(o cli.Opt) bool { return o.Word >= subStart(r) })
}

func SubOpts(r cli.Result) []cli.Opt {
	return slices.DeleteFunc(slices.Clone(r.Opts), func(o cli.Opt) bool { return o.Word < subStart(r) })
}

type GitSetting struct {
	Key, Value string
	// fromEnv marks --config-env, whose value names a variable to read
	fromEnv bool
}

func (c Call) GitSettings() []GitSetting {
	r, ok := c.Git()
	if !ok {
		return nil
	}
	return Settings(r)
}

// Settings is the -c and --config-env settings among a git command's global options, keys lowercased
func Settings(r cli.Result) []GitSetting {
	var out []GitSetting
	for _, o := range gitGlobals(r) {
		if o.Is("-c", "--config-env") && len(o.Values) > 0 {
			key, value, _ := strings.Cut(o.Values[0], "=")
			out = append(out, GitSetting{strings.ToLower(key), value, o.Is("--config-env")})
		}
	}
	return out
}

func (c Call) Repo() string {
	d := c.Dir
	r, _ := c.Git()
	for _, o := range gitGlobals(r) {
		if o.Is("-C") && len(o.Values) > 0 {
			d = ResolveIn(d, o.Values[0])
		}
	}
	return d
}

// GitElsewhere reports a repo git finds some way Repo cannot follow:
// --git-dir, --work-tree, core.worktree, or find -execdir, which runs once per match
func (c Call) GitElsewhere() bool {
	r, _ := c.Git()
	return slices.ContainsFunc(gitGlobals(r), func(o cli.Opt) bool { return o.Is("--git-dir", "--work-tree") }) ||
		slices.ContainsFunc(c.GitSettings(), func(s GitSetting) bool { return s.Key == "core.worktree" }) ||
		slices.Contains(c.prefix, "-execdir") || slices.Contains(c.prefix, "-okdir")
}
