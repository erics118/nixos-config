package main

import (
	"agent-guard/internal/cli"
	"agent-guard/internal/shell"
	"slices"
	"strings"
)

// block rm, unlink, find -delete, and an rsync that deletes at either end (--del, --delete*, --remove-source-files,
// its alias --remove-sent-files, or a prefix rsync may read as one), since they delete with no way back.
// trash keeps a way back
func blockRm(h *hook) decision {
	if h.anyCall(deletes) {
		return deny("Agents never run rm, unlink, find -delete, or rsync --delete or --remove-source-files. Delete with `trash <path>` instead. On macOS it keeps Finder's Put Back. On Linux it is trash-cli, restored with `trash-restore`.")
	}
	return decision{}
}

func deletes(c shell.Call) bool {
	switch c.Program() {
	case "rm", "unlink":
		return true
	case "find":
		return slices.Contains(c.Args(), "-delete")
	case "rsync":
		p := c.Parsed()
		return p.Has("--del", "--delete", "--remove-source-files", "--remove-sent-files").Possible() ||
			slices.ContainsFunc(p.Opts, func(o cli.Opt) bool { return strings.HasPrefix(o.Name, "--delete") })
	}
	return false
}
