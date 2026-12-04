package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"time"

	"agent-guard/internal/workspace"
)

// format the edited file with the project's own treefmt, reached through the direnv devShell
// (nix-direnv cached, no flake eval). silently no-ops for non-direnv projects or shells without treefmt
func treefmtOnEdit(h *hook) (string, int) {
	f := h.str("file_path")
	if f == "" || !workspace.IsFile(f) {
		return "", 0
	}
	if _, err := exec.LookPath("direnv"); err != nil {
		return "", 0
	}
	// walk up to the project root, the dir holding .envrc
	d := filepath.Dir(f)
	for d != "/" && !workspace.IsFile(filepath.Join(d, ".envrc")) {
		up := filepath.Dir(d)
		if up == d {
			break
		}
		d = up
	}
	if !workspace.IsFile(filepath.Join(d, ".envrc")) {
		return "", 0
	}
	// direnv tracks allowed .envrc files by resolved path, so a symlinked root reads as blocked
	d = workspace.Real(d)
	home := os.Getenv("HOME")
	// roots whose .envrc should not trigger formatting
	if d == "" || slices.Contains([]string{home, home + "/dev", home + "/dev/other"}, d) {
		return "", 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), treefmtTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "direnv", "exec", d, "treefmt", f)
	cmd.Dir = d
	_ = cmd.Run()
	return "", 0
}

// a stale nix-direnv cache rebuilds the devShell on the first format, so a hung format is given up on
var treefmtTimeout = 20 * time.Second
