package main

import (
	"path/filepath"

	"agent-guard/internal/workspace"
)

// the shared steps of the checks about where a path leads through symlinks

// approvedRoots are where nix-managed links point, under home with its own links resolved
func approvedRoots() []string {
	home := workspace.Home()
	return []string{home + "/nixos-config", home + "/nixos-config-private", home + "/.config"}
}

// leavesManaged is where p lands when a link along it leads outside the approved roots, or ""
func leavesManaged(p string) string {
	if real := throughLink(p); real != "" && !workspace.Under(real, approvedRoots()...) {
		return real
	}
	return ""
}

func leavesReason(real string) string {
	return "This write goes through a symlink to " + real + ", outside the nix-managed roots, so it would change a file the path does not name. Write the real path, or ask the user."
}

// root-owned macOS system links, trusted as if written by their real path
var systemAliases = []string{"/tmp", "/var", "/etc"}

// throughLink is where p lands when a link along its existing part leads elsewhere, or "" when none does
func throughLink(p string) string {
	lexical := filepath.Clean(p)
	for _, a := range systemAliases {
		if real := workspace.Real(a); real != "" && workspace.Under(lexical, a) {
			lexical = real + lexical[len(a):]
		}
	}
	existing, rest := lexical, ""
	for !workspace.Exists(existing) {
		parent := filepath.Dir(existing)
		if parent == existing {
			return ""
		}
		existing, rest = parent, filepath.Join(filepath.Base(existing), rest)
	}
	resolved := filepath.Join(workspace.Real(existing), rest)
	if resolved == lexical {
		return ""
	}
	return resolved
}
