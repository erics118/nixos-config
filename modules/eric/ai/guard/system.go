package main

import (
	"context"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"

	"agent-guard/internal/shell"
)

// the shared steps of the checks about commands that build or activate the nix system, such as a just recipe

// a command that activates the system (a rebuild or nh switch), as seen in a just recipe's dry run
var activates = regexp.MustCompile(`\b(darwin-rebuild|nixos-rebuild)\b[^\n]*\bswitch\b|\bnh\b[^\n]*\bswitch\b`)

// isSwitch reports a command that activates the system, where a missed untracked file is worse than a
// wasted build: a rebuild or nh switch directly, or a just recipe whose dry run runs one
func isSwitch(h *hook, c shell.Call, dir string) bool {
	switch c.Program() {
	case "darwin-rebuild", "nixos-rebuild", "nh":
		return slices.Contains(c.Args(), "switch")
	case "just":
		if runs, ok := h.recipeRuns(c, dir, activates); ok {
			return runs
		}
		return slices.Contains(c.Args(), "switch")
	}
	return false
}

// recipeRuns reports whether the just recipe c names runs a line re matches, from just's dry run in dir.
// ok is false when there is no dry run to read: an option that would run or change something, or a dry run
// that failed or timed out. the caller then judges by the recipe's name
func (h *hook) recipeRuns(c shell.Call, dir string, re *regexp.Regexp) (runs, ok bool) {
	args, ok := justDryRunArgs(c.Args())
	if !ok {
		return false, false
	}
	out, ok := h.justDryRun(dir, args)
	return ok && shell.LineMatch(re, out), ok
}

type dryRun struct {
	out string
	ok  bool
}

// justDryRun is just's dry run of a recipe in dir. it runs once per call, since several checks read it,
// and has a deadline, since a just that stalls would stall the guard. ok is false when it failed or timed out
func (h *hook) justDryRun(dir string, args []string) (string, bool) {
	key := dir + "\x00" + strings.Join(args, "\x00")
	if r, seen := h.dryRuns[key]; seen {
		return r.out, r.ok
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "just", append([]string{"--dry-run"}, args...)...)
	cmd.Dir = dir
	cmd.WaitDelay = time.Second
	out, err := cmd.CombinedOutput()
	if h.dryRuns == nil {
		h.dryRuns = map[string]dryRun{}
	}
	h.dryRuns[key] = dryRun{string(out), err == nil}
	return string(out), err == nil
}

// justDryRunArgs is what the dry run may pass on: -f and -d with their values, and the recipes.
// any other option, such as --command, --init, or --edit, would run or change something, so it gets no dry run
func justDryRunArgs(a []string) ([]string, bool) {
	var out []string
	for i := 0; i < len(a); i++ {
		switch w := a[i]; {
		case w == "-f" || w == "--justfile" || w == "-d" || w == "--working-directory":
			out = append(out, w, shell.At(a, i+1))
			i++
		case strings.HasPrefix(w, "--justfile=") || strings.HasPrefix(w, "--working-directory="):
			out = append(out, w)
		case strings.HasPrefix(w, "-"):
			return nil, false
		default:
			out = append(out, w)
		}
	}
	return out, true
}
