package main

import (
	"regexp"
	"slices"
	"strings"

	"agent-guard/internal/cli"
	"agent-guard/internal/ghpolicy"
	"agent-guard/internal/shell"
)

// a sha-1 or sha-256 commit hash, written in full
var fullHash = regexp.MustCompile(`^([0-9a-fA-F]{40}|[0-9a-fA-F]{64})$`)

// gh run list --commit matches only a full hash, so a short one lists nothing and a wait on it never ends
func blockGhShortSHA(h *hook) decision {
	for _, c := range h.calls {
		if c.Program() != "gh" {
			continue
		}
		r := ghpolicy.Resolve(c.Argv)
		if r.Is("gh", "run", "list") != cli.Yes {
			continue
		}
		hash, m := r.Value("-c", "--commit")
		if m == cli.No {
			continue
		}
		// a value the shell fills in is short when the command makes short hashes and no full one
		literal := m == cli.Yes && !strings.ContainsAny(hash, "$`")
		if (literal && !fullHash.MatchString(hash)) || (!literal && h.anyCall(makesShortHash) && !h.anyCall(makesFullHash)) {
			return deny(`gh run list --commit matches only the full commit hash, so a short one lists no runs. Pass --commit "$(git rev-parse <hash>)", without --short or %h.`)
		}
	}
	return decision{}
}

// git rev-parse --short and a %h format print an abbreviated hash
func makesShortHash(c shell.Call) bool {
	a := c.Args()
	return c.Program() == "git" && (slices.Contains(a, "rev-parse") && slices.ContainsFunc(a, func(w string) bool { return strings.HasPrefix(w, "--short") }) ||
		slices.ContainsFunc(a, func(w string) bool { return strings.Contains(w, "%h") }))
}

// git rev-parse with no long option, such as --short or --show-toplevel, and a %H format print a full hash
func makesFullHash(c shell.Call) bool {
	a := c.Args()
	return c.Program() == "git" && (slices.Contains(a, "rev-parse") && !slices.ContainsFunc(a, func(w string) bool { return strings.HasPrefix(w, "--") }) ||
		slices.ContainsFunc(a, func(w string) bool { return strings.Contains(w, "%H") }))
}
