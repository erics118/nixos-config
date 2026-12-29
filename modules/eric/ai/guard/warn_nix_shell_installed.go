package main

import (
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"agent-guard/internal/shell"
)

// warn when nix shell fetches a program that is already on PATH. the call still runs: the result is the same,
// only slower, and the guard's PATH may differ from the shell's. a shell is skipped, since it runs tools the packages
// supply, and so is a program whose first match on the guard's PATH is in systemDirs, unless currentSystem names it
func warnNixShellInstalled(h *hook) decision {
	var found []string
	for _, c := range h.calls {
		p := c.Program()
		if !c.NixShelled() || p == "" || p == shell.Unknown || strings.Contains(p, "/") || shell.IsShell(p) {
			continue
		}
		if path, err := exec.LookPath(p); err == nil && usableCopy(path) && !slices.Contains(found, p+" ("+path+")") {
			found = append(found, p+" ("+path+")")
		}
	}
	if len(found) > 0 {
		return decision{context: []string{"Already on PATH: " + strings.Join(found, ", ") + ". Run it directly, without nix shell. Check with `command -v <tool>` before reaching for nix shell."}}
	}
	return decision{}
}

// the system's own bin folders, whose copies, such as Apple's old make or the python3 stub, nixpkgs may be wanted over
var systemDirs = []string{"/usr/bin", "/bin", "/usr/sbin", "/sbin"}

// system copies current enough that nixpkgs' copy gains nothing, such as Apple's sqlite3
var currentSystem = []string{"sqlite3"}

func usableCopy(path string) bool {
	return !slices.Contains(systemDirs, filepath.Dir(path)) || slices.Contains(currentSystem, filepath.Base(path))
}
