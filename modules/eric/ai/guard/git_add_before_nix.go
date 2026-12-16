package main

import (
	"cmp"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"agent-guard/internal/cli"
	"agent-guard/internal/shell"
	"agent-guard/internal/workspace"
)

var nixWord = regexp.MustCompile(`(^|\W)(nix|nh|darwin-rebuild|nixos-rebuild|home-manager)(\W|$)`)

// warn on flake-evaluating commands when untracked files exist: flakes only see git-tracked files,
// so a new module, config file, or skill is silently invisible and the change appears to do nothing.
// a warning, not a block, since the miss is recoverable (git add -N and rerun)
func gitAddBeforeNix(h *hook) decision {
	// by flake, whether every untracked file was counted, or only those a dev shell is built from
	checked := map[string]bool{}
	note, asking := "", false
	for _, c := range h.calls {
		// a cd the guard cannot follow leaves no repo to check. the check only warns, so it lets the call run
		if c.Moved && len(c.Dirs()) == 0 {
			continue
		}
		devShell := c.Program() == "nix" && slices.Contains([]string{"develop", "shell"}, shell.At(shell.NixCommand(c.Argv), 0))
		for _, dir := range h.paths(c, ".") {
			if !evaluatesFlake(h, c, dir) {
				continue
			}
			for _, f := range flakePaths(c) {
				// a path that is no folder, such as a misread option value, is checked as the call's own directory
				flake := shell.ResolveIn(dir, f)
				if !workspace.IsDir(flake) {
					flake = dir
				}
				if all, seen := checked[flake]; all || (seen && devShell) {
					continue
				}
				checked[flake] = !devShell
				if untracked := untrackedInFlake(flake, devShell); untracked != "" {
					note = "Untracked files are invisible to flake eval. If your change should take effect, stage only the files you created, not their content, with git add -N: " + untracked + ". Stage nothing unrelated. Staging is not permission to commit."
					asking = asking || isSwitch(h, c, dir)
				}
			}
		}
	}
	// a wasted build is recoverable, so it warns. a system activation that silently drops the change is not
	// caught in time by a warning after it runs, so it asks first
	if asking {
		return ask(note + " This activates the system, so approve it (the warning would otherwise land only after the change).")
	}
	if note != "" {
		return decision{context: []string{note}}
	}
	return decision{}
}

// the note names this many files, since a repo can hold hundreds
const maxUntracked = 8

// untrackedInFlake names the untracked files of the repo that holds flake, .nix files first, or "" when there are
// none or the repo has no flake.nix at its top. a dev shell is built only from .nix files and flake.lock
func untrackedInFlake(flake string, devShell bool) string {
	root := workspace.GitOut(flake, "rev-parse", "--show-toplevel")
	if root == "" || !workspace.IsFile(filepath.Join(root, "flake.nix")) {
		return ""
	}
	var nix, other []string
	for f := range strings.SplitSeq(workspace.GitOut(root, "ls-files", "--others", "--exclude-standard"), "\n") {
		switch {
		case strings.HasSuffix(f, ".nix"):
			nix = append(nix, f)
		case f != "" && (!devShell || filepath.Base(f) == "flake.lock"):
			other = append(other, f)
		}
	}
	files := append(nix, other...)
	if n := len(files) - maxUntracked; n > 0 {
		return fmt.Sprintf("%s and %d more", strings.Join(files[:maxUntracked], " "), n)
	}
	return strings.Join(files, " ")
}

// flakePaths is where the local flakes a call evaluates live: each installable's or --flake's path, before any #,
// or . when it names none. a remote flake such as nixpkgs#jq has no local files. options that read local files,
// such as --inputs-from or --file, count too, and any other option's value counts as local, so a misread still warns
func flakePaths(c shell.Call) []string {
	var out []string
	named := false
	add := func(w string) {
		named = true
		if remoteFlake.MatchString(w) {
			return
		}
		p, _, _ := strings.Cut(w, "#")
		out = append(out, cmp.Or(strings.TrimPrefix(strings.TrimPrefix(p, "path:"), "git+file://"), "."))
	}
	switch c.Program() {
	case "nix":
		sub := shell.NixCommand(c.Argv)
		start := 1
		if shell.At(sub, 0) == "flake" {
			start = 2
		}
		// the program and its arguments after --command, -c, or -- are not installables
		words := sub[min(start, len(sub)):]
		if i := slices.IndexFunc(words, func(w string) bool { return w == "--command" || w == "-c" || w == "--" }); i >= 0 {
			words = words[:i]
		}
		p := shell.ParseArgs("nix", words)
		for _, w := range p.Operands {
			add(w)
		}
		for _, o := range p.Opts {
			switch {
			case (o.Name == "--inputs-from" || o.Name == "--override-input") && len(o.Values) > 0:
				add(o.Values[len(o.Values)-1])
			case slices.Contains([]string{"--expr", "--file", "-f", "--reference-lock-file"}, o.Name):
				add(".")
			}
		}
	case "darwin-rebuild", "nixos-rebuild", "home-manager":
		if f, m := c.Parsed().Value("--flake"); m == cli.Yes {
			add(f)
		}
	}
	if !named {
		return []string{"."}
	}
	return out
}

var remoteFlake = regexp.MustCompile(`^(nixpkgs([/#]|$)|(github|gitlab|sourcehut):|(git\+)?(https?|ssh)://|tarball\+)`)

// evaluatesFlake reports a call that evaluates the flake in dir.
// a just recipe counts only when its dry run calls nix, since many repos with a flake use just for other builds.
// a dry run that fails or times out falls back to the recipe name, so an unreadable justfile still warns
func evaluatesFlake(h *hook, c shell.Call, dir string) bool {
	a, t := c.Argv, c.Program()
	switch {
	case t == "nix":
		sub := shell.NixCommand(a)
		return slices.Contains([]string{"build", "eval", "run", "shell", "bundle", "copy", "develop", "fmt", "repl"}, shell.At(sub, 0)) ||
			(shell.At(sub, 0) == "flake" && slices.Contains([]string{"check", "show", "metadata"}, shell.At(sub, 1)))
	case t == "nh":
		return (shell.At(a, 1) == "darwin" || shell.At(a, 1) == "os" || shell.At(a, 1) == "home") && (shell.At(a, 2) == "build" || shell.At(a, 2) == "switch")
	case t == "just":
		if runs, ok := h.recipeRuns(c, dir, nixWord); ok {
			return runs
		}
		return slices.ContainsFunc(c.Args(), func(w string) bool { return slices.Contains([]string{"build", "switch", "check", "dev"}, w) })
	}
	return slices.Contains([]string{"darwin-rebuild", "nixos-rebuild", "home-manager"}, t)
}
