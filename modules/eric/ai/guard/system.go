package main

import (
	"context"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"

	"agent-guard/internal/cli"
	"agent-guard/internal/shell"
)

var switchers = []string{"darwin-rebuild", "nixos-rebuild", "nh"}

var activates = regexp.MustCompile(`\b(` + strings.Join(switchers, "|") + `)\b[^\n]*\bswitch\b`)

// isSwitch reports a command that activates the system, where a missed untracked file is worse than a
// wasted build: a rebuild or nh switch directly, or a just recipe whose dry run runs one
func isSwitch(h *hook, c shell.Call, dir string) bool {
	switch p := c.Program(); {
	case slices.Contains(switchers, p):
		return slices.Contains(c.Args(), "switch")
	case p == "just":
		if runs, ok := h.recipeRuns(c, dir, activates); ok {
			return runs
		}
		return slices.Contains(c.Args(), "switch")
	}
	return false
}

// recipeRuns reports whether the just recipe c names runs a line re matches, from just's dry run in dir.
// ok is false when there is no dry run to read, and the caller then judges by the recipe's name
func (h *hook) recipeRuns(c shell.Call, dir string, re *regexp.Regexp) (runs, ok bool) {
	// --show prints the recipe and runs nothing
	if first, _, _ := strings.Cut(shell.At(c.Args(), 0), "="); first == "--show" || first == "-s" {
		return false, true
	}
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

// it runs once per call, since several checks read it,
// and has a deadline, since a just that stalls would stall the guard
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

// any option but -f and -d, such as --command, --init, or --edit, would run or change something,
// so it gets no dry run
func justDryRunArgs(a []string) ([]string, bool) {
	p := shell.ParseArgs("just", a)
	ok := !slices.Contains(a, "--") && !slices.ContainsFunc(p.Opts, func(o cli.Opt) bool {
		return !slices.Contains([]string{"-f", "--justfile", "-d", "--working-directory"}, o.Name)
	})
	return a, ok
}
