package main

import (
	"agent-guard/internal/shell"
	"slices"
	"strings"
)

// block rm and the other tools that delete with no way back. trash keeps a way back
func blockRm(h *hook) decision {
	if h.anyCall(deletes) {
		return deny("Agents never run rm, unlink, find -delete, or rsync --delete or --remove-source-files. Delete with `trash <path>` instead. On macOS it keeps Finder's Put Back. On Linux it is trash-cli, restored with `trash-restore`.")
	}
	return decision{}
}

// deletes reports rm, unlink, a find with -delete, or an rsync that deletes files at either end
func deletes(c shell.Call) bool {
	switch c.Program() {
	case "rm", "unlink":
		return true
	case "find":
		return slices.Contains(c.Args(), "-delete")
	case "rsync":
		return slices.ContainsFunc(c.Parsed().Opts, func(o shell.Opt) bool {
			return o.Name == "--del" || strings.HasPrefix(o.Name, "--delete") || o.Name == "--remove-source-files"
		})
	}
	return false
}
