package shell

import (
	"cmp"
	"path/filepath"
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
			inner.moveTo(d)
		}
		if g := wrapperLen(c.Argv, true); g > 0 && g != n {
			alt := c.behind(g)
			alt.Loc = inner.Loc.clone()
			out = append(out, alt)
		}
		if findActions(inner.Argv) != nil {
			found = callsOf(inner)
		} else {
			out = append(out, inner)
		}
	}
	if xargsHides(c.Argv) {
		out[0].Hidden = hiddenInput
	}
	if n := wrapperStep(c.Argv, false); n > 0 && abbrevValue(c.Argv[:min(n, len(c.Argv))]) {
		out[0].Hidden = hiddenOpt
	}
	if runnerHidden(c.Argv) {
		out[0].Hidden = hiddenRunner
	}
	for i := range out {
		out[i].setShellCode()
	}
	return append(out, found...)
}

func findCalls(c Call, acts [][2]int) []Call {
	out := []Call{c}
	out[0].Wrapper = true
	fd := c.Program() == "fd"
	if fd {
		// the words from -x on are the command's, not fd's
		out[0] = out[0].first(acts[0][0] - 1)
	}
	out[0].setShellCode()
	for _, a := range acts {
		inner := c.behind(a[0]).first(a[1] - a[0])
		// -execdir and -okdir run in each match's directory
		if d := c.Argv[a[0]-1]; d == "-execdir" || d == "-okdir" {
			inner.moveTo("")
		}
		// find puts each match where it finds {}, so a program word that holds one runs a program the match names
		named := strings.Contains(At(inner.Argv, 0), "{}")
		if fd {
			named = fdPlaceholder.MatchString(inner.Argv[0])
			inner.Argv = fdMatch(inner.Argv)
			inner.dyn, inner.Spans = make([]bool, len(inner.Argv)), nil
			if d, m := value(out[0].Parsed(), "-C", "--base-directory"); m.Possible() {
				inner.moveTo(ResolveIn(c.Dir, d))
			}
		}
		calls := callsOf(inner)
		if named {
			calls[0].Hidden = hiddenFind
		}
		out = append(out, calls...)
	}
	return out
}

// first is c cut to its first k words
func (c Call) first(k int) Call {
	c.Argv, c.dyn = c.Argv[:k], c.dyn[:k]
	if c.Spans != nil {
		c.Spans = c.Spans[:k]
	}
	return c
}

var fdPlaceholder = regexp.MustCompile(`\{(//?|\.|/\.)?\}`)

// fdMatch stands Unknown in for the match, which fd puts in each placeholder, or after the last word when there is none
func fdMatch(words []string) []string {
	var out []string
	for _, w := range words {
		out = append(out, fdPlaceholder.ReplaceAllLiteralString(w, Unknown))
	}
	if slices.Equal(out, words) {
		out = append(out, Unknown)
	}
	return out
}

// fdExec is where the command after fd's -x or -X starts and ends. it is 0, 0 for a form the guard does not split:
// a command in the option's own word, as --exec=rm, or words after the command's ;, which are fd's again
func fdExec(a []string) (start, end int) {
	if program(At(a, 0)) != "fd" {
		return 0, 0
	}
	r := ParseArgs("fd", a[1:])
	i := slices.IndexFunc(r.Opts, func(o cli.Opt) bool { return o.Is("-x", "-X", "--exec", "--exec-batch") })
	if i < 0 || r.Opts[i].Last == r.Opts[i].Word {
		return 0, 0
	}
	start, end = r.Opts[i].Last, len(a)
	if j := slices.Index(a[start:], ";"); j >= 0 {
		end = start + j
	}
	if end == start || end < len(a)-1 {
		return 0, 0
	}
	return start, end
}

// findActions is where each command that find -exec or fd -x runs starts and ends
func findActions(a []string) [][2]int {
	if start, end := fdExec(a); start > 0 {
		return [][2]int{{start, end}}
	}
	if program(At(a, 0)) != "find" {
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
	s := specs.Runners[program(At(a, 0))]
	if s == nil {
		return false
	}
	r := cli.Resolve(s, a)
	return !r.Resolved && len(r.Unknown()) > 0
}

func (c Call) behind(n int) Call {
	inner := c
	inner.Argv, inner.dyn, inner.prefix = c.Argv[n:], c.dyn[n:], slices.Concat(c.prefix, c.Argv[:n])
	if c.Spans != nil {
		inner.Spans = c.Spans[n:]
	}
	inner.Env = slices.Concat(c.Env, slices.DeleteFunc(slices.Clone(c.Argv[1:n]), func(w string) bool { return !cli.EnvWord.MatchString(w) }))
	return inner.nixRunArgs()
}

// nixRunArgs drops the -- that ends nix run's own options, which nix keeps from the installable it runs
func (c Call) nixRunArgs() Call {
	i := len(c.prefix) - 1
	for i >= 0 && program(c.prefix[i]) != "nix" {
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

// xargsHides reports an xargs whose input becomes code: the command a bare wrapper or eval takes from the input,
// or a replace string in the program name or a script. -i and a bare --replace mean {}, and a replace option
// the guard cannot read, such as --repl, hides it too
func xargsHides(a []string) bool {
	if program(At(a, 0)) != "xargs" {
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
	replace, m := value(LeadingArgs("xargs", a[1:n]), "-I", "-J", "-i", "--replace")
	switch {
	case m == cli.Maybe:
		return true
	case m == cli.No:
		return false
	case replace == "":
		replace = "{}"
	}
	s, _ := scriptOf(inner)
	return strings.Contains(inner[0], replace) || strings.Contains(s, replace)
}

// abbrevValue reports a wrapper option the guard may read only as a prefix of one of the wrapper's value options,
// as env --uns for --unset, which may take the next word, so neither reading shows where the command starts
func abbrevValue(a []string) bool {
	name := program(At(a, 0))
	var names []string
	for _, o := range valueOpts[cmp.Or(sameOpts[name], name)] {
		names = append(names, o.Names...)
	}
	return LeadingArgs(name, a[1:]).Unsure(names...)
}

func Base(s string) string { return s[strings.LastIndex(s, "/")+1:] }

func At(a []string, i int) string {
	if i < len(a) {
		return a[i]
	}
	return ""
}

func afterWord(a []string, words ...string) int {
	for i, w := range a {
		if slices.Contains(words, w) {
			return i + 1
		}
	}
	return 0
}

func NixCommand(a []string) []string {
	return LeadingArgs("nix", a[min(1, len(a)):]).Operands
}

// NixShelled reports a call that runs behind nix shell, which fetches packages onto PATH first
func (c Call) NixShelled() bool {
	for i, w := range c.prefix {
		if program(w) == "nix" && At(NixCommand(c.prefix[i:]), 0) == "shell" {
			return true
		}
	}
	return false
}

// DirenvExec is the folder and program a call behind direnv exec names, or "" for both when it has none or the guard
// cannot tell the folder. the program can itself be a wrapper, such as npx
func (c Call) DirenvExec() (dir, prog string) {
	for i, w := range c.prefix {
		if program(w) != "direnv" || At(c.prefix, i+1) != "exec" {
			continue
		}
		dir = At(c.prefix, i+2)
		if !filepath.IsAbs(dir) {
			if c.Dir == "" {
				return "", ""
			}
			dir = filepath.Join(c.Dir, dir)
		}
		return dir, cmp.Or(At(c.prefix, i+3), At(c.Argv, 0))
	}
	return "", ""
}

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
		name := program(a[0])
		lead := LeadingArgs(name, a[1:n])
		switch name {
		// a -C or -D the guard may not read, such as --chd, moves to a directory it cannot tell
		case "env", "sudo":
			flag := map[string]string{"env": "-C", "sudo": "-D"}[name]
			if v, m := value(lead, flag, "--chdir"); m == cli.Yes {
				dir, moved = ResolveIn(dir, v), true
			} else if m == cli.Maybe {
				return "", true
			}
		case "find":
			if slices.Contains(a[1:n], "-execdir") || slices.Contains(a[1:n], "-okdir") {
				return "", true
			}
		}
		a = a[n:]
	}
}

// greedy reads a wrapper option the table does not list as one that takes a value
func wrapperStep(a []string, greedy bool) int {
	if len(a) == 0 {
		return 0
	}
	c := program(a[0])
	read := LeadingArgs
	if greedy {
		read = GreedyArgs
	}
	lead := read(c, a[1:])
	end := lead.End
	switch {
	case c == "command" && lead.Has("-v", "-V") == cli.Yes:
	case slices.Contains(wrappers, c):
		return end
	// a lock file or a duration comes before the command
	case c == "flock" || c == "timeout" || c == "gtimeout":
		return end + 1
	// BSD script runs its command after the output file. script -c takes it as a script instead
	case c == "script" && ParseArgs("script", a[1:]).Has("-c", "--command") != cli.Yes:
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
			if j := LeadingArgs("nix", sub[1:]).End; j < len(sub) {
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

func IsShell(p string) bool { return slices.Contains(shells, p) }

// these shells take a syntax the parser cannot read
var foreignShells = []string{"csh", "tcsh", "fish"}
