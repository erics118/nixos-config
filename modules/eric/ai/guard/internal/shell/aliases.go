package shell

import (
	"cmp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"agent-guard/internal/workspace"
)

// aliases caches git alias lookups by repo and name, and the names git runs as commands, for one command
type aliases struct {
	cwd      string
	defs     map[string]string
	commands []string
}

// expand rewrites a git call whose subcommand is an alias in the call's repo into the command it stands for.
// it returns any shell code that runs and where: a shell alias's code at the top of the repo,
// or the script the expanded command runs, such as difftool -x's
func (a *aliases) expand(c *Call) (script, dir string) {
	dir = c.Repo()
	if g := gitWordsOf(*c); dir == "" && g != nil && !a.command(g[0]) {
		c.Hidden = hiddenAlias
		return "", ""
	}
	expanded := false
	for rounds := 0; ; rounds++ {
		g := gitWordsOf(*c)
		// git runs its own command over an alias of the same name, so only another name is looked up
		if g == nil || dir == "" || a.command(g[0]) {
			break
		}
		def := a.def(dir, g[0])
		if def == "" {
			break
		}
		// an alias can name another, and a chain longer than this is not followed
		if rounds == maxAliases {
			c.Hidden = hiddenAlias
			return "", ""
		}
		if body, ok := strings.CutPrefix(def, "!"); ok {
			return shellAlias(c, g, body), cmp.Or(workspace.GitOut(dir, "rev-parse", "--show-toplevel"), dir)
		}
		words, ok := aliasWords(def)
		if !ok {
			c.Hidden = hiddenAlias
			return "", ""
		}
		globals := c.Argv[:len(c.Argv)-len(g)]
		c.Argv = slices.Concat(globals, words, g[1:])
		c.dyn = make([]bool, len(c.Argv))
		c.Spans = nil
		expanded = true
	}
	if !expanded {
		return "", ""
	}
	if s, ok := scriptOf(c.Argv); ok {
		return s, dir
	}
	return "", ""
}

// gitWordsOf is the subcommand or alias of a git call and the words after it, or nil
func gitWordsOf(c Call) []string {
	r, ok := c.Git()
	if !ok {
		return nil
	}
	return GitWords(r)
}

// def is alias name's definition in the repo at dir, read once per repo and name
func (a *aliases) def(dir, name string) string {
	key := dir + "\x00" + name
	d, ok := a.defs[key]
	if !ok {
		d = workspace.GitOut(dir, "config", "--get", "alias."+name)
		a.defs[key] = d
	}
	return d
}

// shellAlias is the shell code a ! alias runs, with the words after the alias quoted as its arguments.
// git then runs only that code, so the call keeps only git and its global options
func shellAlias(c *Call, g []string, body string) string {
	quoted := []string{body}
	for _, w := range g[1:] {
		quoted = append(quoted, ShellQuote(w))
	}
	n := len(c.Argv) - len(g)
	c.Argv, c.dyn = c.Argv[:n], c.dyn[:n]
	if c.Spans != nil {
		c.Spans = c.Spans[:n]
	}
	return strings.Join(quoted, " ")
}

// command reports a git subcommand that is a command, built in or a git-* program, rather than an alias
func (a *aliases) command(name string) bool {
	if a.commands == nil {
		a.commands = strings.Fields(workspace.GitOut(a.cwd, "--list-cmds=main,others"))
	}
	return slices.Contains(a.commands, name)
}

// aliasWords splits an alias's text into words as git does, with shell quoting.
// text that is more than one plain command, or has a value the guard cannot know, does not split
func aliasWords(def string) ([]string, bool) {
	f, err := parse(def)
	if err != nil || len(f.Stmts) != 1 {
		return nil, false
	}
	ce, ok := f.Stmts[0].Cmd.(*syntax.CallExpr)
	if !ok || len(ce.Assigns) > 0 || len(f.Stmts[0].Redirs) > 0 {
		return nil, false
	}
	st := newState("")
	var out []string
	for _, a := range ce.Args {
		if st.dynamic(a) {
			return nil, false
		}
		out = append(out, st.fields(a)...)
	}
	return out, true
}

const maxAliases = 5

// ShellQuote quotes s for a shell, as one word
func ShellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
