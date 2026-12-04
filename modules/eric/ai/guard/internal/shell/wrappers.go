package shell

import (
	"regexp"
	"slices"
	"strings"

	"agent-guard/internal/cli"
	"agent-guard/internal/cli/specs"
)

// callsOf is c as written and, behind a wrapper, again as the command it wraps. a wrapper option the table
// does not list may take a value, so the command a greedy reading finds is checked too, before the real one
func callsOf(c Call) []Call {
	if acts := findActions(c.Argv); len(acts) > 0 {
		return findCalls(c, acts)
	}
	out := []Call{c}
	var found []Call
	if n := wrapperLen(c.Argv, false); n > 0 {
		out[0].Wrapper = true
		inner := c.behind(n)
		if d, moved := wrapperDir(c.Argv, c.Dir); moved {
			inner.Dir, inner.Moved = d, true
			if d != "" {
				inner.Maybe = nil
			}
		}
		if g := wrapperLen(c.Argv, true); g > 0 && g != n {
			alt := c.behind(g)
			alt.Dir, alt.Maybe, alt.Moved = inner.Dir, inner.Maybe, inner.Moved
			out = append(out, alt)
		}
		// a find at the end of the chain splits into its actions
		if findActions(inner.Argv) != nil {
			found = callsOf(inner)
		} else {
			out = append(out, inner)
		}
	}
	if xargsHides(c.Argv) {
		out[0].Hidden = hiddenInput
	}
	if runnerHidden(c.Argv) {
		out[0].Hidden = hiddenRunner
	}
	for i := range out {
		out[i].setShellCode()
	}
	return append(out, found...)
}

// findCalls is a find as written and each command its -exec, -execdir, -ok, or -okdir actions run
func findCalls(c Call, acts [][2]int) []Call {
	out := []Call{c}
	out[0].Wrapper = true
	out[0].setShellCode()
	for _, a := range acts {
		inner := c.behind(a[0])
		k := a[1] - a[0]
		inner.Argv, inner.dyn = inner.Argv[:k], inner.dyn[:k]
		if inner.Spans != nil {
			inner.Spans = inner.Spans[:k]
		}
		// -execdir and -okdir run in each match's directory
		if d := c.Argv[a[0]-1]; d == "-execdir" || d == "-okdir" {
			inner.Dir, inner.Maybe, inner.Moved = "", nil, true
		}
		out = append(out, callsOf(inner)...)
	}
	return out
}

// findActions is the word range of each command a find runs: from after -exec and the like to its ; or {} +
func findActions(a []string) [][2]int {
	if Base(At(a, 0)) != "find" {
		return nil
	}
	var acts [][2]int
	for i := 1; i < len(a); i++ {
		if !slices.Contains([]string{"-exec", "-execdir", "-ok", "-okdir"}, a[i]) {
			continue
		}
		start := i + 1
		end := start
		for end < len(a) && a[end] != ";" && !(a[end] == "+" && a[end-1] == "{}") {
			end++
		}
		if end > start {
			acts = append(acts, [2]int{start, end})
		}
		i = end
	}
	return acts
}

// runnerHidden reports a runner given a global option its spec does not know, so the guard cannot tell what it runs
func runnerHidden(a []string) bool {
	s := specs.Runners[Base(At(a, 0))]
	if s == nil {
		return false
	}
	r := cli.Resolve(s, a)
	return !r.Resolved && len(r.Unknown()) > 0
}

// behind is the call the first n words wrap, with the wrappers' NAME=value words in its env
func (c Call) behind(n int) Call {
	inner := c
	inner.Argv, inner.dyn, inner.prefix = c.Argv[n:], c.dyn[n:], slices.Concat(c.prefix, c.Argv[:n])
	if c.Spans != nil {
		inner.Spans = c.Spans[n:]
	}
	inner.Env = slices.Concat(c.Env, slices.DeleteFunc(slices.Clone(c.Argv[1:n]), func(w string) bool { return !envWord.MatchString(w) }))
	return inner.nixRunArgs()
}

// nixRunArgs drops the -- that ends nix run's own options, which nix keeps from the installable it runs
func (c Call) nixRunArgs() Call {
	i := len(c.prefix) - 1
	for i >= 0 && Base(c.prefix[i]) != "nix" {
		i--
	}
	k := slices.Index(c.Argv, "--")
	// the nix run must be the last wrapper, the one that runs this call
	if i < 0 || At(NixCommand(c.prefix[i:]), 0) != "run" || wrapperStep(slices.Concat(c.prefix[i:], c.Argv[:1]), false) != len(c.prefix)-i || k < 1 {
		return c
	}
	c.Argv, c.dyn = slices.Delete(slices.Clone(c.Argv), k, k+1), slices.Delete(slices.Clone(c.dyn), k, k+1)
	if c.Spans != nil {
		c.Spans = slices.Delete(slices.Clone(c.Spans), k, k+1)
	}
	return c
}

var envWord = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

// xargsHides reports an xargs whose input becomes code: the command a bare wrapper or eval takes from the input,
// or a -I replace string in the program name or a script
func xargsHides(a []string) bool {
	if Base(At(a, 0)) != "xargs" {
		return false
	}
	n := wrapperStep(a, false)
	inner := a[min(n, len(a)):]
	if n == 0 || len(inner) == 0 {
		return false
	}
	if m := wrapperStep(inner, false); m >= len(inner) || (program(inner[0]) == "eval" && len(inner) == 1) {
		return true
	}
	replace, ok := LeadingArgs("xargs", a[1:n]).Value("-I", "-J", "--replace")
	if !ok || replace == "" {
		return false
	}
	s, _ := scriptOf(inner)
	return strings.Contains(inner[0], replace) || strings.Contains(s, replace)
}

func Base(s string) string { return s[strings.LastIndex(s, "/")+1:] }

// At is a[i], or "" past the end
func At(a []string, i int) string {
	if i < len(a) {
		return a[i]
	}
	return ""
}

// afterWord is the index after the first of words in a, or 0
func afterWord(a []string, words ...string) int {
	for i, w := range a {
		if slices.Contains(words, w) {
			return i + 1
		}
	}
	return 0
}

// NixCommand is the nix subcommand and the words after it, past any global options
func NixCommand(a []string) []string {
	return LeadingArgs("nix", a[min(1, len(a)):]).Operands
}

// wrapperLen is how many leading words are wrappers around the real command
func wrapperLen(a []string, greedy bool) int {
	if n := wrapperStep(a, greedy); n > 0 && n < len(a) {
		// a find runs several commands, so callsOf splits it instead
		if findActions(a[n:]) != nil {
			return n
		}
		return n + wrapperLen(a[n:], greedy)
	}
	return 0
}

// wrapperDir is where a wrapper chain runs its command, and whether a wrapper moved it:
// env -C and sudo -D move it, and find -execdir makes it unknown
func wrapperDir(a []string, dir string) (string, bool) {
	moved := false
	for {
		n := wrapperStep(a, false)
		if n <= 0 || n >= len(a) {
			return dir, moved
		}
		lead := LeadingArgs(Base(a[0]), a[1:n])
		switch Base(a[0]) {
		case "env":
			if v, ok := lead.Value("-C", "--chdir"); ok {
				dir, moved = ResolveIn(dir, v), true
			}
		case "sudo":
			if v, ok := lead.Value("-D", "--chdir"); ok {
				dir, moved = ResolveIn(dir, v), true
			}
		case "find":
			if slices.Contains(a[1:n], "-execdir") || slices.Contains(a[1:n], "-okdir") {
				return "", true
			}
		}
		a = a[n:]
	}
}

// wrapperStep is how many leading words the first wrapper and its options take, or 0.
// greedy reads a wrapper option the table does not list as one that takes a value
func wrapperStep(a []string, greedy bool) int {
	if len(a) == 0 {
		return 0
	}
	c := Base(a[0])
	lead := readArgs(c, a[1:], true, greedy)
	end := 1 + lead.End
	switch {
	case c == "command" && lead.Has("-v", "-V"):
	case slices.Contains(wrappers, c):
		return end
	// a lock file or a duration comes before the command
	case c == "flock" || c == "timeout" || c == "gtimeout":
		return end + 1
	// BSD script runs its command after the output file. script -c takes it as a script instead
	case c == "script" && !ParseArgs("script", a[1:]).Has("-c", "--command"):
		return end + 1
	// zsh's - runs its command as a login shell would
	case c == "-":
		return 1
	case c == "direnv" && At(a, 1) == "exec":
		return 3
	case c == "just":
		return afterWord(a, "-c", "--command")
	case specs.Runners[c] != nil:
		resolve := cli.Resolve
		if greedy {
			resolve = cli.ResolveGreedy
		}
		if r := resolve(specs.Runners[c], a); len(r.Path) >= 2 {
			return r.End
		}
		return 0
	case c == "nix":
		sub := NixCommand(a)
		k := len(a) - len(sub)
		switch At(sub, 0) {
		case "develop", "shell":
			if j := afterWord(sub, "-c", "--command"); j > 0 {
				return k + j
			}
		// the installable runs as a command named after the part past the #
		case "run":
			if j := 1 + LeadingArgs("nix", sub[1:]).End; j < len(sub) {
				return k + j
			}
		}
	case c == "find":
		return afterWord(a, "-exec", "-execdir", "-ok", "-okdir")
	}
	return 0
}

// wrappers run the command after their options, as in sudo -u root cmd
var wrappers = []string{"env", "exec", "doas", "ionice", "caffeinate", "stdbuf", "xcrun", "sudo", "nice", "xargs", "arch", "sandbox-exec",
	"command", "builtin", "nohup", "time", "noglob", "nocorrect", "chronic", "unbuffer", "coproc", "uvx", "npx", "bunx"}

var shells = []string{"sh", "bash", "zsh", "dash", "ksh", "mksh", "oksh", "yash"}

// these shells take a syntax the parser cannot read
var foreignShells = []string{"csh", "tcsh", "fish"}
