package shell

import (
	"agent-guard/internal/cli"
	"agent-guard/internal/cli/specs"
	"slices"
	"strings"
)

// Git is the call resolved against the git spec, and whether the call runs git
func (c Call) Git() (cli.Result, bool) {
	if c.Program() != "git" {
		return cli.Result{}, false
	}
	if c.git != nil {
		return *c.git, true
	}
	return cli.Resolve(specs.Git, c.Argv), true
}

// GitSub is the subcommand path below git, such as worktree add: empty for git alone,
// and shorter than the words name when they are not resolved
func GitSub(r cli.Result) []string {
	if len(r.Path) == 0 {
		return nil
	}
	return r.Path[1:]
}

// subStart is the index of the word git reads as its subcommand or an alias, past its global options
func subStart(r cli.Result) int {
	if len(r.PathWords) > 1 {
		return r.PathWords[1]
	}
	return r.End
}

// GitWords is the subcommand or alias and the words after it, or nil for git alone
func GitWords(r cli.Result) []string {
	if i := subStart(r); i < len(r.Words) {
		return r.Words[i:]
	}
	return nil
}

// gitGlobals is git's options before its subcommand, and SubOpts the options after it
func gitGlobals(r cli.Result) []cli.Opt {
	return slices.DeleteFunc(slices.Clone(r.Opts), func(o cli.Opt) bool { return o.Word >= subStart(r) })
}

func SubOpts(r cli.Result) []cli.Opt {
	return slices.DeleteFunc(slices.Clone(r.Opts), func(o cli.Opt) bool { return o.Word < subStart(r) })
}

// a GitSetting is one -c or --config-env setting before git's subcommand. fromEnv marks --config-env,
// whose value names a variable to read
type GitSetting struct {
	Key, Value string
	fromEnv    bool
}

func (c Call) GitSettings() []GitSetting {
	r, ok := c.Git()
	if !ok {
		return nil
	}
	var out []GitSetting
	for _, o := range gitGlobals(r) {
		if o.Is("-c", "--config-env") && len(o.Values) > 0 {
			key, value, _ := strings.Cut(o.Values[0], "=")
			out = append(out, GitSetting{strings.ToLower(key), value, o.Is("--config-env")})
		}
	}
	return out
}

// Repo is the directory git runs in: the call's dir, then each -C in turn, as git applies them. "" when unknown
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
