package main

import (
	"agent-guard/internal/shell"
	"fmt"
	"slices"
)

// block a write the guard cannot place: a relative path after a cd it cannot follow, such as cd "$d", or a path
// built from a value it cannot resolve. a tracked file, a symlink, or a git config could be behind it.
// a new file or folder, as mkdir or touch makes, is exempt
func blockUnresolvedWrite(h *hook) decision {
	for _, w := range h.written() {
		if w.placement != placed && !w.Creates {
			if w.placement == fromCd {
				return deny(fmt.Sprintf("This command writes %s after a cd the guard cannot follow, so it cannot tell which file that is. Use an absolute path, or cd to a literal path.", w.Word))
			}
			return deny(fmt.Sprintf("This command writes %s, a path built from a value the guard cannot resolve, so it cannot tell which file that is. Write to a literal path, such as one new-scratch.sh prints.", w.Word))
		}
	}
	if slices.ContainsFunc(h.interpreterCalls(), func(c shell.Call) bool { return len(c.Dirs()) == 0 && shell.WritesFiles(c) }) {
		return deny("This script writes files after a cd the guard cannot follow, so it cannot tell which files those are. cd to a literal path first.")
	}
	return decision{}
}
