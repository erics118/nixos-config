package main

import (
	"agent-guard/internal/workspace"
	"slices"
)

// block shell edits of git-tracked files: anything written, a script's writes included, onto a tracked file
// skips the edit tool, so the change never shows as a diff and /rewind cannot undo it. binary files, which the edit
// tool cannot change either, and a new file or folder, as mkdir or touch makes, are exempt
func blockShellEdit(h *hook) decision {
	for _, w := range h.written() {
		if !w.Creates && slices.ContainsFunc(w.paths, workspace.Editable) {
			return deny(w.Word + " is tracked by git. Use the edit tool so the change shows as a diff and /rewind can undo it.")
		}
	}
	return decision{}
}
