package main

import (
	"path/filepath"
	"slices"

	"agent-guard/internal/workspace"
)

// block shell edits of git-tracked files: anything written, a script's writes included, onto a tracked file
// skips the edit tool, so the change never shows as a diff and /rewind cannot undo it. binary files, which the edit
// tool cannot change either, and a new file or folder, as mkdir or touch makes, are exempt.
// an existing note is held to the same rule, since .eric is untracked and git could not bring its old text back
func blockShellEdit(h *hook) decision {
	for _, w := range h.written() {
		if w.Creates {
			continue
		}
		if slices.ContainsFunc(w.paths, workspace.Editable) {
			return deny(w.Word + " is tracked by git. Use the edit tool so the change shows as a diff and /rewind can undo it.")
		}
		if slices.ContainsFunc(w.paths, existingNote) {
			return deny(w.Word + " is a note the user reads. Use the edit tool so the change shows as a diff and /rewind can undo it.")
		}
	}
	return decision{}
}

func existingNote(p string) bool {
	return workspace.InTree(p, ".eric/notes") && filepath.Ext(p) == ".md" && workspace.IsFile(p)
}
