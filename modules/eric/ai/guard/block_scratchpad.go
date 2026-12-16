package main

import (
	"regexp"
	"slices"
)

// claude's own per-session temp folder
var scratchpad = regexp.MustCompile(`/claude-\d+/.+/scratchpad(/|$)`)

// block writes into claude's own scratchpad, which its system prompt tells it to use. the user wants task files under
// .eric/scratch, where they can find them and a reboot does not clear them. reads stay allowed
func blockScratchpad(h *hook) decision {
	for _, w := range h.written() {
		if slices.ContainsFunc(append(w.paths, w.Word), scratchpad.MatchString) {
			return deny("The user wants nothing in Claude's own scratchpad. Make the task's folder with ~/.agents/bin/new-scratch.sh <topic> and write there.")
		}
	}
	return decision{}
}
