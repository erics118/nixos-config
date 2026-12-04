package main

import (
	"fmt"

	"agent-guard/internal/ghpolicy"
)

// agents use gh read-only: only the commands internal/ghpolicy classifies as reads run, so a new one denies
func blockGhWrite(h *hook) decision {
	for _, c := range h.calls {
		if c.Program() != "gh" {
			continue
		}
		r := ghpolicy.Resolve(c.Argv)
		switch ghpolicy.Judge(r) {
		case ghpolicy.Reads:
		case ghpolicy.ShowsToken:
			return deny("Agents never print the GitHub token.")
		case ghpolicy.Unresolved:
			return deny("The guard cannot tell which gh command this runs: a flag before the subcommand may take the next word as its value, or the subcommand is not one gh lists. Put flags after the subcommand, or tell the user what to run.")
		case ghpolicy.WritesAPI:
			return deny("Agents never write to GitHub through gh api. Use read-only gh api calls, or tell the user what to run. A graphql read must pass one literal query with -f query=..., with values inlined and no $ variables.")
		default:
			return deny(fmt.Sprintf("Agents use gh read-only, and gh %s is not a known read. Tell the user what to run.", ghpolicy.Key(r)))
		}
	}
	return decision{}
}
