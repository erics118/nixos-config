// Package workspace answers questions about paths on this machine: where they lead, what they are,
// and which folder holds them.
package workspace

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Real is the absolute path with every symlink resolved, or "" when that fails
func Real(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return ""
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return ""
	}
	return real
}

// Home is $HOME with its own symlinks resolved, the form real paths under it take
func Home() string {
	home := os.Getenv("HOME")
	return cmp.Or(Real(home), home)
}

// Under reports whether p is one of roots or inside one
func Under(p string, roots ...string) bool {
	return slices.ContainsFunc(roots, func(r string) bool { return p == r || strings.HasPrefix(p, r+"/") })
}

// InTree reports whether p goes through a folder path, such as .eric/scratch, anywhere along it
func InTree(p, folder string) bool {
	return strings.Contains(filepath.Clean(p)+"/", "/"+folder+"/")
}

func IsFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}

func Exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func IsDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func IsLink(p string) bool {
	st, err := os.Lstat(p)
	return err == nil && st.Mode()&os.ModeSymlink != 0
}
