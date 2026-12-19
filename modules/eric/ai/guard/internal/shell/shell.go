// Package shell reads shell commands as zsh would run them: each simple command as a Call, with its words,
// redirects, environment, and directory, and again behind each wrapper and inside each embedded script.
package shell

import (
	"agent-guard/internal/cli"
	"fmt"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// parse reads src as zsh. each call gets its own parser, since a parser keeps state while it reads
func parse(src string) (*syntax.File, error) {
	return syntax.NewParser(syntax.Variant(syntax.LangZsh)).Parse(strings.NewReader(src), "")
}

// Unknown is how a word shows a value the walk cannot know: a command substitution, or a variable set to one.
// a word holding it cannot be placed, so a check that reads words compares against it
const Unknown = "$(...)"

// unknownNumber is how a word shows $((...)), a number the walk does not compute. the 0 keeps it valid shell code in
// a nested script, and a path holding it is as unknown as one holding Unknown
const unknownNumber = "$((0))"

// Call is one simple command. a command behind a wrapper like env or sudo yields a second Call without the wrapper
type Call struct {
	Argv []string
	// dyn marks a bare unquoted $var or $(...), which can expand to nothing
	dyn    []bool
	Redirs []Redir
	// Wrapper marks the call as written, when a stripped copy follows it
	Wrapper bool
	// prefix holds the wrapper words a stripped call ran behind
	prefix []string
	// shellCode is the shell code the call runs: a shell's -c script or here-string, eval's words, a runner's command string
	// such as tmux new-session's, or a command a git setting or an environment variable like GIT_PAGER names
	shellCode []string
	Env       []string
	Loc
	// Piped marks a call that reads the output of the command before it in a pipe
	Piped bool
	// Pipe numbers the pipeline the call is part of, or is 0 outside one
	Pipe int
	// Hidden says why the guard cannot see what this call runs, such as a name from $(...) or a script read from a pipe
	Hidden string
	// Detail names the word behind Hidden and why the guard cannot read it, when the walk knows
	Detail string
	// Spans is each argv word's byte range in the command, for a top-level call whose words are as written
	Spans [][2]int
	// git is the call resolved against the git spec, which Parse stores once aliases are expanded
	git *cli.Result
	// id numbers the call in its walk, and after is the ids of the calls that must succeed before it runs.
	// a call from an alias, which has a walk of its own, has neither
	id    int
	after []int
	// FromAlias marks a call in a git alias's shell code, which Parse lists after the whole command,
	// though it runs where the alias does
	FromAlias bool
}

type Loc struct {
	// Dir is the working directory, or "" when the guard cannot tell
	Dir string
	// Maybe lists the directories a branch could have left the shell in, when Dir is ""
	Maybe []string
	// Moved marks a Dir that a cd, env -C, or sudo -D in the command changed
	Moved bool
	// movedBy is the id of the last cd, or 0 before any
	movedBy int
	// MayBeHome marks a cd to a bare $var or $(...), which goes to $HOME when it expands to nothing
	MayBeHome bool
}

// unsureMove is movedBy after a branch that may have moved, and the id of no call
const unsureMove = -1

func (l Loc) Dirs() []string {
	if l.Dir != "" {
		return []string{l.Dir}
	}
	return l.Maybe
}

// moveTo records a move to d, or to a directory the guard cannot tell when d is "".
// that one may still be under $HOME, so only a known d clears MayBeHome
func (l *Loc) moveTo(d string) {
	l.Dir, l.Maybe, l.Moved, l.MayBeHome = d, nil, true, l.MayBeHome && d == ""
}

func (l Loc) clone() Loc {
	l.Maybe = slices.Clone(l.Maybe)
	return l
}

const (
	hiddenName   = "The guard cannot tell which program this command runs, since its name comes from a variable, a substitution, a glob, or an escape, so it cannot check it. Write the program name literally."
	hiddenStdin  = "A shell here reads its script from standard input, so the guard hooks cannot check it. Pass the script with bash -c, a here-string, or a heredoc."
	hiddenShell  = "This command runs a csh, tcsh, or fish script, whose syntax the guard cannot parse. Use bash or zsh."
	hiddenInput  = "xargs here builds a command or a script from its input, which the guard cannot see. Loop over the input in the shell instead."
	hiddenSetup  = "This command sets BASH_ENV or ZDOTDIR, or a git setting such as core.hooksPath or --config-env, which runs code the guard cannot see."
	hiddenZsh    = "zsh's (e) expansion flag or an e or + glob qualifier runs code the guard cannot see. Write the command out."
	hiddenProg   = "An interpreter here reads its program from standard input, so the guard cannot check it. Pass the program with -c or -e, a here-string, or a heredoc."
	hiddenText   = "This awk or sed program runs a command, writes to a file it names by an expression, or comes from an option the guard cannot read, such as a prefix of --expression, so the guard cannot see what it does. Write the output with a shell redirect, and spell options out in full."
	hiddenOpt    = "An option here gives a command, a script, or a directory in a form the guard cannot read, such as a prefix of its long name, so it cannot check it. Spell the option out in full."
	hiddenShadow = "This command runs a name the command redefined through zsh's functions or aliases arrays or the alias builtin, whose code the guard cannot see. Run the commands directly."
	hiddenFind   = "find -exec or -ok, or fd -x, here runs a program named by the match ({}), which the guard cannot see. Name the program literally and pass {} as its argument."
	hiddenAlias  = "The guard cannot read this git alias, since it runs in a repo the guard cannot tell, its text is more than one plain command, or it names a long chain of aliases. Run the git command it stands for."
	hiddenRunner = "This runner has a global option the guard does not know, so it cannot tell which command the runner runs. Put the options after run or exec, or drop them."
)

// OnlyUnclear reports a Hidden reason that means the guard could not read part of a command. the others mean the command
// is built to run code no one can see, such as a script piped into a shell
func OnlyUnclear(hidden string) bool {
	return slices.Contains([]string{hiddenName, hiddenInput, hiddenProg, hiddenText, hiddenOpt, hiddenFind, hiddenRunner}, hidden)
}

type Redir struct {
	Op   syntax.RedirOperator
	Word string
	// Alt is the target rendered with each var that holds one of two values taking its other one, such as empty
	// after a failed cd, when that differs from word. a write check resolves it too
	Alt string
	// SafeName marks a word whose expansions after its last literal / never hold a / or make .., so its file stays
	// in the folder the literal part names
	SafeName bool
	hdoc     *string
	// HdocSpan is the heredoc body's byte range in the command, when the call is top level
	HdocSpan *[2]int
}

// Parse walks the agent's command and expands each git alias in it once, so every check reads the command an
// alias stands for. a shell alias's code is walked as a script, and an alias that keeps calling one is cut off
// as a deep script is
func Parse(src, cwd string) ([]Call, error) {
	calls, err := parseCalls(src, cwd)
	if err != nil {
		return nil, err
	}
	a := &aliases{cwd: cwd, defs: map[string]string{}}
	scripts := 0
	for i := 0; i < len(calls); i++ {
		s, dir := a.expand(&calls[i])
		if s == "" {
			continue
		}
		if scripts++; scripts > maxDepth {
			return nil, fmt.Errorf("git aliases run more than %d shell commands", maxDepth)
		}
		more, err := parseScript(s, dir)
		if err != nil {
			return nil, err
		}
		for j := range more {
			more[j].FromAlias, more[j].id, more[j].after = true, 0, nil
		}
		calls = append(calls, more...)
	}
	// the words are final now, so each git call is resolved once for every check that reads it
	for i := range calls {
		if r, ok := calls[i].Git(); ok {
			calls[i].git = &r
		}
	}
	return calls, nil
}
