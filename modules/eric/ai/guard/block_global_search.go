package main

import (
	"agent-guard/internal/cli"
	"agent-guard/internal/shell"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// a filesystem-wide root: / , /nix, /nix/store, /nix/var(/nix), whole $HOME / ~ / /home/<user>, a huge or hang-prone
// system root, the data volume, or a whole mounted volume. bounded subpaths (. , ~/proj, /nix/store/<hash>-name) pass
var searchRoot = regexp.MustCompile(`^(/|~/?|\$HOME/?|/nix(/(store|var(/nix)?))?/?|/(home|Users)(/[^/]+)?/?|` +
	`/(usr|var|proc|sys|dev|opt|System|Library|Applications|private|Volumes)/?|/System/Volumes/Data/?|/Volumes/[^/]+/?)\*?$`)

var searchTools = []string{"find", "fd", "rg", "grep", "egrep", "fgrep", "ugrep", "ag", "ack"}

// atRoot reports a path that names a filesystem-wide root, as written or once cleaned, so /. and /tmp/.. count
func atRoot(p string) bool {
	if searchRoot.MatchString(p) {
		return true
	}
	clean := shell.ResolveIn("/", p)
	return absolute(p) && (searchRoot.MatchString(clean) || clean == filepath.Clean(os.Getenv("HOME")))
}

// block a searchTools search rooted at / or another filesystem-wide root, which is slow and can hang on special mounts.
// a relative path counts from where the search runs, after any cd in the command. a relative search after an
// unquoted cd $var is blocked too, since cd goes to $HOME when $var is empty, and so is a root a $(...) builds
func blockGlobalSearch(h *hook) decision {
	for _, c := range h.calls {
		if !slices.Contains(searchTools, c.Program()) {
			continue
		}
		paths := searchPaths(c)
		var relative []string
		for _, p := range paths {
			if !absolute(p) {
				relative = append(relative, p)
			}
		}
		if len(paths) == 0 && searchesHere(c) {
			relative = []string{"."}
		}
		root := slices.ContainsFunc(paths, atRoot)
		// a cd's own target counts. without one, . stays allowed, so a session started in ~ can still search it,
		// but a path such as .. climbs from the harness cwd
		dirs := c.Dirs()
		if !c.Moved {
			dirs = []string{h.cwd}
			relative = slices.DeleteFunc(relative, func(p string) bool { return p == "." || p == "./" })
		}
		for _, d := range dirs {
			root = root || slices.ContainsFunc(relative, func(p string) bool { return atRoot(shell.ResolveIn(d, p)) })
		}
		if root {
			return deny("find, fd, rg, or grep rooted at a filesystem-wide directory (/, /nix, ~, $HOME, /home/<user>, /Users/<user>, or a system root) scans far too much and can hang on special mounts. Search from a specific directory instead (e.g. `fd <pattern> .` or `fd <pattern> /path/to/project`).")
		}
		if c.MayBeHome && len(relative) > 0 {
			return deny("A relative search after an unquoted `cd $var` or `cd $(...)` scans all of $HOME when the expansion is empty, since cd then goes there. Guard it: `cd -- \"${var:?}\"`.")
		}
		if slices.ContainsFunc(paths, func(p string) bool { return strings.Contains(p, shell.Unknown) }) && h.substitutedWord(c) {
			return deny("A search path here comes from a command substitution, so the guard cannot tell whether it is a filesystem-wide root. Write the path literally.")
		}
	}
	return decision{}
}

// substitutedWord reports a word of c the guard cannot know that a $(...) or `...` builds, as written in the command.
// a word with no position, inside a nested script, may be one, and a plain $var, as a loop gives, is not
func (h *hook) substitutedWord(c shell.Call) bool {
	for i, w := range c.Argv {
		if i == 0 || !strings.Contains(w, shell.Unknown) {
			continue
		}
		if c.Spans == nil {
			return true
		}
		if raw := h.command[c.Spans[i][0]:c.Spans[i][1]]; strings.Contains(raw, "$(") || strings.Contains(raw, "`") {
			return true
		}
	}
	return false
}

// searchesHere reports a search that scans the current directory when it names no path
func searchesHere(c shell.Call) bool {
	return c.Program() != "grep" || c.Parsed().Has("-r", "-R", "--recursive", "--dereference-recursive").Possible()
}

// find's options before its roots, as GNU and BSD find take them. -f names a root
var findLeading = []string{"-H", "-L", "-P", "-E", "-X", "-d", "-s", "-x", "-O", "-D", "-f"}

// find takes its roots before the first expression word, after options like -H, -L, -P, -O3, or -D debug.
// fd, rg, and grep take the pattern first and paths after it, unless --files, -e, -f, or a path flag names them
func searchPaths(c shell.Call) []string {
	a := c.Args()
	var out []string
	if c.Program() == "find" {
		lead := shell.LeadingArgs("find", a)
		roots := lead.Words[lead.End:]
		for _, o := range lead.Opts {
			// an expression such as -name, read as a cluster of letters, starts before any root
			if !slices.Contains(findLeading, o.Name) {
				roots = nil
				break
			}
			if o.Name == "-f" {
				out = append(out, o.Values...)
				// -fvalue is a root to BSD find, and an expression such as -follow to GNU find, which then searches .
				if len(o.Values) > 0 && lead.Words[o.Last] != o.Values[0] {
					out, roots = append(out, "."), nil
					break
				}
			}
		}
		for _, w := range roots {
			if w != "" && strings.ContainsAny(w[:1], "-(!") {
				break
			}
			out = append(out, w)
		}
		return out
	}
	p := c.Parsed()
	out = p.Operands
	// fd takes no pattern option, and rg and grep take no pattern word once -e or -f names one.
	// a prefix that may be one of these reads as a flag, so the first operand still stands for the pattern
	patternFlag := c.Program() != "fd" && p.Has("-e", "-f", "--regexp", "--file") == cli.Yes
	if p.Has("--files") != cli.Yes && !patternFlag && len(out) > 0 {
		out = out[1:]
	}
	for _, name := range []string{"--base-directory", "--search-path"} {
		if dir, m := p.Value(name); m == cli.Yes {
			out = append(out, dir)
		}
	}
	return out
}
