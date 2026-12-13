package main

import (
	"agent-guard/internal/shell"
	"slices"
)

// prompt before defaults changes an app or system setting. reads stay allowed
func askDefaultsWrite(h *hook) decision {
	if h.anyCall(func(c shell.Call) bool {
		sub := shell.At(shell.LeadingArgs("defaults", c.Args()).Operands, 0)
		return c.Program() == "defaults" && slices.Contains([]string{"write", "delete", "import", "rename"}, sub)
	}) {
		return ask("defaults changes an app or system setting. Approve it, or run it yourself.")
	}
	return decision{}
}
