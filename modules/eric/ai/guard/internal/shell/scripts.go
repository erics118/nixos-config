package shell

import (
	"agent-guard/internal/cli"
	"agent-guard/internal/cli/specs"
	"maps"
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// unreadable is the script scriptOf gives for an option that may name one in a form the guard cannot read.
// no word holds a NUL, so it never stands for a real script
const unreadable = "\x00unreadable"

func scriptOf(a []string) (string, bool) {
	words := a[min(1, len(a)):]
	switch c := program(At(a, 0)); {
	case c == "eval":
		return strings.Join(words, " "), true
	// watch joins its words into a script for sh -c
	case c == "watch":
		return strings.Join(LeadingArgs("watch", words).Operands, " "), true
	case c == "script" || c == "flock" || c == "nix-shell" || c == "npx":
		s, m := value(ParseArgs(c, words), "-c", "--command", "--run", "--call")
		if m == cli.Maybe {
			return unreadable, true
		}
		return s, m == cli.Yes
	// env runs the first -S, and an -S it may read in a form the guard cannot, such as --sp, is an unknown script
	case c == "env":
		lead := LeadingArgs("env", words)
		split := []string{"-S", "--split-string"}
		if _, m := value(lead, split...); m == cli.Maybe {
			return unreadable, true
		} else if m == cli.Yes {
			return At(lead.Values(split...), 0), true
		}
		return "", false
	// trap - resets a signal, and trap with only -l or -p prints
	case c == "trap":
		ops := ParseArgs("trap", words).Operands
		return At(ops, 0), len(ops) > 0 && ops[0] != "-"
	case c == "git":
		r := cli.Resolve(specs.Git, a)
		g := GitWords(r)
		switch {
		case At(g, 0) == "submodule" && slices.Contains(g, "foreach"):
			return strings.Join(LeadingArgs("git submodule foreach", g[slices.Index(g, "foreach")+1:]).Operands, " "), true
		case At(g, 0) == "bisect" && At(g, 1) == "run":
			return strings.Join(g[2:], " "), true
		case r.Is("git", "difftool") == cli.Yes:
			v, m := r.Value("-x", "--extcmd")
			return v, m.Possible()
		}
	// a shell reads its options up to the first operand, -c among them, and takes that operand as the script
	case slices.Contains(shells, c):
		if lead := LeadingArgs(c, words); lead.Has("-c").Possible() {
			return At(lead.Operands, 0), len(lead.Operands) > 0
		}
	}
	return "", false
}

// Info reports a call that only prints help or its version: --help or --version read as its own option,
// not as another option's value, such as nix --arg x --help
func Info(a []string) bool {
	return ParseArgs(program(At(a, 0)), a[min(1, len(a)):]).Has("--help", "--version") == cli.Yes
}

// pipeFile names a pipe, so a shell that runs it as a script file reads hidden input
func pipeFile(w string) bool {
	return w == "/dev/stdin" || strings.HasPrefix(w, "/dev/fd/") || strings.HasPrefix(w, "/proc/self/fd/") || w == Unknown
}

func readsScript(a []string) bool {
	words := a[min(1, len(a)):]
	switch c := program(At(a, 0)); {
	case slices.Contains(shells, c):
		lead := LeadingArgs(c, words)
		// -n parses the script but runs nothing, so where the script comes from does not matter.
		// help counts only among the shell's own options, since a word after them goes to the script
		if lead.Has("-n", "--help", "--version") == cli.Yes {
			return false
		}
		return lead.Has("-s").Possible() || len(lead.Operands) == 0 || pipeFile(lead.Operands[0])
	// source passes the words after its file to the script, so a --help there is the script's, not help
	case c == "source" || c == ".":
		return pipeFile(At(ParseArgs(c, words).Operands, 0))
	// help is read among nix's own options and then the subcommand's, either of which can take --help as a value
	case c == "nix":
		sub := NixCommand(a)
		if At(sub, 0) != "develop" && At(sub, 0) != "shell" {
			return false
		}
		help := ParseArgs("nix", a[1:len(a)-len(sub)]).Has("--help", "--version") == cli.Yes ||
			ParseArgs("nix "+sub[0], sub[1:]).Has("--help", "--version") == cli.Yes
		return !help && afterWord(sub, "-c", "--command") == 0
	case Info(a):
		return false
	case c == "sudo":
		lead := LeadingArgs("sudo", words)
		return len(lead.Operands) == 0 && lead.Has("-s", "-i", "--shell", "--login").Possible()
	case c == "nix-shell":
		return ParseArgs("nix-shell", words).Has("--run", "--command") != cli.Yes
	}
	return false
}

// the options that give an interpreter its program, or make it print and exit
var programOpts = map[string][]string{
	"python": {"-c", "-m", "-V", "-h"},
	"node":   {"-e", "-p", "--eval", "--print", "-v", "-h", "--check"},
	"ruby":   {"-e", "-v", "-h"},
	"perl":   {"-e", "-E", "-v", "-V", "-h"},
}

// readsProgram reports an interpreter given no program file, or -, and no option that gives it one,
// which reads its program from standard input
func readsProgram(a []string) bool {
	g := Interpreter(program(At(a, 0)))
	if g == "" || LeadingArgs(g, a[1:]).Has("--help", "--version") == cli.Yes {
		return false
	}
	p := ParseArgs(g, a[1:])
	return (len(p.Operands) == 0 || p.Operands[0] == "-") && p.Has(programOpts[g]...) != cli.Yes
}

func Interpreter(name string) string {
	if !interpreters.MatchString(name) {
		return ""
	}
	if strings.HasPrefix(name, "python") {
		return "python"
	}
	return name
}

func (c Call) hereText() (string, bool) {
	for _, r := range c.Redirs {
		if r.Op == syntax.WordHdoc {
			return r.Word, true
		}
		if (r.Op == syntax.Hdoc || r.Op == syntax.DashHdoc) && r.hdoc != nil {
			return *r.hdoc, true
		}
	}
	return "", false
}

// variables whose value is a command that a program runs through a shell
var commandVars = []string{"GIT_PAGER", "GIT_EDITOR", "GIT_SEQUENCE_EDITOR", "GIT_EXTERNAL_DIFF", "GIT_SSH_COMMAND", "GIT_SSH",
	"GIT_ASKPASS", "SSH_ASKPASS", "PAGER", "EDITOR", "VISUAL"}

// variables that name a startup file a shell reads before its script
var startupVars = []string{"BASH_ENV", "ZDOTDIR"}

func (c *Call) setShellCode() {
	a := c.Argv
	if slices.Contains(foreignShells, program(At(a, 0))) && LeadingArgs(program(At(a, 0)), a[min(1, len(a)):]).Has("--help", "--version") != cli.Yes {
		c.Hidden = hiddenShell
		return
	}
	if s, ok := scriptOf(a); ok && s == unreadable {
		c.Hidden = hiddenOpt
	} else if ok {
		c.shellCode = append(c.shellCode, s)
	} else if readsScript(a) {
		if s, ok := c.hereText(); ok {
			c.shellCode = append(c.shellCode, s)
		} else {
			c.Hidden = hiddenStdin
		}
	} else if _, ok := c.hereText(); !ok && readsProgram(a) {
		c.Hidden = hiddenProg
	} else if t := c.Program(); (t == "awk" || t == "sed") && programWrites(*c).runs {
		c.Hidden = hiddenText
	}
	c.shellCode = append(c.shellCode, tmuxScripts(a)...)
	c.shellCode = append(c.shellCode, rexScripts(a)...)
	for _, kv := range c.Env {
		name, value, _ := strings.Cut(kv, "=")
		switch {
		case slices.Contains(commandVars, name):
			c.shellCode = append(c.shellCode, value)
		case slices.Contains(startupVars, name):
			c.Hidden = hiddenSetup
		}
	}
	scripts, hides := c.gitConfigScripts()
	c.shellCode = append(c.shellCode, scripts...)
	if hides {
		c.Hidden = hiddenSetup
	}
}

// GitCommandKey matches the git settings whose value is a command git runs
var GitCommandKey = regexp.MustCompile(`^(core\.(fsmonitor|pager|editor|sshcommand|askpass|alternaterefscommand)|diff\.external|` +
	`sequence\.editor|credential\.(.+\.)?helper|gpg\.(.+\.)?program|pager\..+|(diff|merge|filter)\..+\.(textconv|command|driver|clean|smudge|process))$`)

// gitConfigScripts is the commands a git call's -c settings run. core.hooksPath, or a command setting
// read from the environment with --config-env, hides what runs
func (c Call) gitConfigScripts() (scripts []string, hides bool) {
	for _, s := range c.GitSettings() {
		switch {
		case s.Key == "core.hookspath" || (GitCommandKey.MatchString(s.Key) && s.fromEnv):
			hides = true
		case GitCommandKey.MatchString(s.Key):
			scripts = append(scripts, strings.TrimPrefix(s.Value, "!"))
		}
	}
	return scripts, hides
}

// tmux subcommands that run a shell command or type keys, by their short names too
var tmuxRunners = map[string]string{"new-session": "new-session", "new": "new-session", "new-window": "new-window", "neww": "new-window",
	"split-window": "split-window", "splitw": "split-window", "respawn-pane": "respawn-pane", "respawnp": "respawn-pane",
	"respawn-window": "respawn-window", "respawnw": "respawn-window", "run-shell": "run-shell", "run": "run-shell",
	"display-popup": "display-popup", "popup": "display-popup", "pipe-pane": "pipe-pane", "pipep": "pipe-pane", "if-shell": "if-shell", "if": "if-shell",
	"send-keys": "send-keys", "send": "send-keys"}

// tmuxRunnersFor is the runners a tmux command word names: its own name or alias, or, since tmux also reads a unique
// prefix of a name, every runner it starts. an ambiguous prefix tmux refuses, so reading it as each runner is safe.
// display is display-message's alias, which tmux takes over the prefix of display-popup
func tmuxRunnersFor(word string) []string {
	if name, ok := tmuxRunners[word]; ok {
		return []string{name}
	}
	if word == "" || word == "display" {
		return nil
	}
	var out []string
	for _, name := range slices.Sorted(maps.Values(tmuxRunners)) {
		if strings.HasPrefix(name, word) && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

var (
	// the keys that end a line, so the shell in the pane runs it
	lineKeys = []string{"Enter", "C-m", "C-j", "KPEnter"}
	// tmux key names that type no text
	keyName = regexp.MustCompile(`^([CMS]-.|Escape|Tab|BTab|BSpace|Up|Down|Left|Right|Home|End|PageUp|PageDown|PPage|NPage|DC|IC|F[0-9]+)$`)
)

// typedLines is each line of the text tmux send-keys types, which the pane's shell runs as a command.
// the last line is checked too, since a later Enter runs it
func typedLines(keys []string) []string {
	var out []string
	var line strings.Builder
	for _, k := range keys {
		switch {
		case slices.Contains(lineKeys, k):
			out = append(out, line.String())
			line.Reset()
		case k == "Space":
			line.WriteString(" ")
		case !keyName.MatchString(k):
			line.WriteString(k)
		}
	}
	return slices.DeleteFunc(append(out, line.String()), func(s string) bool { return strings.TrimSpace(s) == "" })
}

// rexScripts is the text rex send types into a terminal, checked as the command it runs there
func rexScripts(a []string) []string {
	if program(At(a, 0)) != "rex" {
		return nil
	}
	ops := LeadingArgs("rex", a[1:]).Operands
	if At(ops, 0) != "send" {
		return nil
	}
	return typedLines([]string{strings.Join(ParseArgs("rex send", ops[1:]).Operands, " ")})
}

// TmuxCommands splits the words after tmux's own options into the commands it chains with ;
// a word ending in ; ends a command too, unless tmux's own \ escapes that ;
func TmuxCommands(ops []string) [][]string {
	var out [][]string
	var cmd []string
	for _, w := range ops {
		end := false
		if s, ok := strings.CutSuffix(w, ";"); ok {
			if t, escaped := strings.CutSuffix(s, `\`); escaped {
				w = t + ";"
			} else {
				w, end = s, true
			}
		}
		if w != "" || !end {
			cmd = append(cmd, w)
		}
		if end && len(cmd) > 0 {
			out = append(out, cmd)
			cmd = nil
		}
	}
	if len(cmd) > 0 {
		out = append(out, cmd)
	}
	return out
}

func tmuxScripts(a []string) []string {
	if program(At(a, 0)) != "tmux" {
		return nil
	}
	var out []string
	lead := LeadingArgs("tmux", a[1:])
	if s, m := lead.Value("-c"); m.Possible() {
		out = append(out, s)
	}
	for _, cmd := range TmuxCommands(lead.Operands) {
		for _, name := range tmuxRunnersFor(At(cmd, 0)) {
			ops := ParseArgs("tmux "+name, cmd[1:]).Operands
			switch name {
			case "send-keys":
				out = append(out, typedLines(ops)...)
				continue
			// if-shell runs its condition as shell code, and its then and else commands as tmux commands
			case "if-shell":
				for _, s := range ops[min(1, len(ops)):] {
					out = append(out, "tmux "+s)
				}
				ops = ops[:min(1, len(ops))]
			}
			if len(ops) > 0 {
				out = append(out, strings.Join(ops, " "))
			}
		}
	}
	return out
}
