package main

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"agent-guard/internal/cli"
	"agent-guard/internal/shell"
)

// the shared steps of the checks that keep agents off files and git config keys only the user changes

// pathIs matches a path against re cleaned and lowercased, since macOS ignores case
func pathIs(re *regexp.Regexp) func(string) bool {
	return func(p string) bool { return p != "" && shell.LineMatch(re, strings.ToLower(filepath.Clean(p))) }
}

var (
	// readers write only what written() sees, such as a redirect or awk's print > "file". any other program that
	// names a protected file is denied, so an unknown writer is too
	readers = []string{"rg", "grep", "echo", "printf", "cat", "head", "tail", "less", "bat", "wc", "diff", "ls", "file", "sed", "awk",
		"fd", "find", "stat", "jq"}
	configReads = []string{"--get", "--get-all", "--get-regexp", "--get-urlmatch", "-l", "--list"}
	// the other options a git config read may carry: scope, source, and output format
	configReadOpts = []string{"--global", "--system", "--local", "--worktree", "-f", "--file", "--blob", "--includes", "--no-includes",
		"--show-origin", "--show-scope", "--name-only", "-z", "--null", "--type", "--default", "--bool", "--int", "--path", "--all"}
)

// setsConfigKey reports a git config command that names a key matching key and does not only read it
func setsConfigKey(r cli.Result, key *regexp.Regexp) bool {
	if r.Under("git", "config") != cli.Yes {
		return false
	}
	names := slices.ContainsFunc(shell.GitWords(r), func(w string) bool { return key.MatchString(strings.ToLower(w)) })
	return names && !onlyReadsConfig(r)
}

// onlyReadsConfig reports a git config get or list, or the older form with a read option and no option outside
// the read and output ones. an unknown option, such as a prefix of a value option, is not a known read
func onlyReadsConfig(r cli.Result) bool {
	if len(r.Unknown()) > 0 {
		return false
	}
	switch shell.At(shell.GitSub(r), 1) {
	case "get", "list":
		return true
	case "":
		opts := shell.SubOpts(r)
		reads := func(o cli.Opt) bool { return o.Is(configReads...) }
		other := func(o cli.Opt) bool { return !reads(o) && !o.Is(configReadOpts...) }
		return slices.ContainsFunc(opts, reads) && !slices.ContainsFunc(opts, other)
	}
	return false
}

// writeOnto is the first write that lands on a path is matches, as written or as the call's directory resolves it
func writeOnto(h *hook, is func(string) bool) (write, bool) {
	for _, w := range h.written() {
		if is(w.Word) || slices.ContainsFunc(w.paths, is) {
			return w, true
		}
	}
	return write{}, false
}

// namedByNonReader is the first protected path a program other than git or a reader names in its arguments.
// a reader's own writes are caught by writeOnto, so naming a path there is a read
func namedByNonReader(h *hook, name *regexp.Regexp, is func(string) bool) (string, bool) {
	for _, c := range h.calls {
		if c.Wrapper || c.Program() == "git" || slices.Contains(readers, c.Program()) {
			continue
		}
		for _, w := range c.Args() {
			if m := name.FindStringSubmatch(strings.ToLower(w)); m != nil {
				return m[1], true
			}
			if slices.ContainsFunc(h.paths(c, w), is) {
				return w, true
			}
		}
	}
	return "", false
}

// scriptNames reports a script, including a heredoc body, whose text names a path name matches
func scriptNames(h *hook, name *regexp.Regexp) bool {
	return slices.ContainsFunc(h.interpreterCalls(), func(c shell.Call) bool { return shell.LineMatch(name, strings.ToLower(c.ScriptText())) })
}
