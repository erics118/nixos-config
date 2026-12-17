package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"agent-guard/internal/shell"
	"agent-guard/internal/workspace"
)

// block direnv exec into the environment this shell already has, for a program that is on PATH there.
// DIRENV_FILE is the .envrc direnv loaded, so another project's environment, and a shell with none, still go through
func blockDirenvExec(h *hook) decision {
	loaded := os.Getenv("DIRENV_FILE")
	if loaded == "" {
		return decision{}
	}
	for _, c := range h.calls {
		dir, p := c.DirenvExec()
		if p == "" || p == shell.Unknown || strings.Contains(p, "/") || envrc(dir) != resolved(loaded) {
			continue
		}
		if _, err := exec.LookPath(p); err == nil {
			return deny("This shell already has the environment of " + filepath.Dir(loaded) + ", and " + p + " is on PATH. Run `" + p + "` without direnv exec.")
		}
	}
	return decision{}
}

// envrc is the .envrc direnv exec would load for dir: the nearest one at or above it, or ""
func envrc(dir string) string {
	for d := resolved(dir); ; d = filepath.Dir(d) {
		if f := filepath.Join(d, ".envrc"); workspace.IsFile(f) {
			return resolved(f)
		}
		if d == filepath.Dir(d) {
			return ""
		}
	}
}

func resolved(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}
