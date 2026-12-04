package main

import (
	"path/filepath"

	"agent-guard/internal/workspace"
)

// a claim written into memory, notes, or a handoff outlives the session, so a premise without a source spreads from there.
// the first such write in a session gets a note on sourcing. the marker in the transcript means it was shown already
func noteDurableWrite(h *hook) decision {
	f := h.str("file_path")
	if f == "" || h.harness != "claude" || h.transcript == "" || !durablePath(filepath.Clean(f)) {
		return decision{}
	}
	if h.shownBefore(durableMarker) {
		return decision{}
	}
	return decision{context: []string{durableMarker + ": later sessions will read it as fact. Each claim in it needs a source opened this session, or a guess mark. Keep any hedge you said in chat. A summary, a memory note, or your own earlier words is not a source."}}
}

const durableMarker = "This file is durable"

// durablePath is a Claude memory file or a file under .eric/notes or .eric/handoffs
func durablePath(p string) bool {
	return (workspace.InTree(p, ".claude/projects") && workspace.InTree(p, "memory")) ||
		workspace.InTree(p, ".eric/notes") || workspace.InTree(p, ".eric/handoffs")
}
