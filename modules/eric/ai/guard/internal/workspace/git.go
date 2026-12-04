package workspace

import (
	"errors"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// GitOut runs git in dir and returns its output without trailing newlines, or "" when it fails
func GitOut(dir string, args ...string) string {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimRight(string(out), "\n")
}

// tracked reports whether f is an existing file that git tracks. where git ignores case, as on macOS,
// the filesystem finds the file under any case, so git's match ignores case too.
// git that cannot start cannot say a file is untracked, so the file counts as tracked
func tracked(f string) bool {
	if !IsFile(f) {
		return false
	}
	dir, name := filepath.Dir(f), filepath.Base(f)
	err := exec.Command("git", "-C", dir, "ls-files", "--error-unmatch", "--", name).Run()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return true
	}
	return err == nil ||
		(GitOut(dir, "config", "--get", "core.ignorecase") == "true" && GitOut(dir, "ls-files", "--", ":(icase)"+name) != "")
}

var textlessInGit = regexp.MustCompile(`^i/-text`)

// binary reports a file git stores as binary, which the edit tool cannot change either
func binary(f string) bool {
	eol := GitOut(filepath.Dir(f), "ls-files", "--eol", "--", filepath.Base(f))
	return slices.ContainsFunc(strings.Split(eol, "\n"), textlessInGit.MatchString)
}

// Editable reports a tracked text file, which only the edit tool should change, so the change shows as a diff
func Editable(f string) bool {
	return tracked(f) && !binary(f)
}

// git's empty tree, a --source with no .gitattributes
const emptyTree = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"

// HasGitAttr reports attr on f from .git/info/attributes alone (user-only), for the agent-verbatim and
// agent-generated opt-outs. --source=<empty tree> and core.attributesFile=/dev/null exclude the working-tree
// and committed .gitattributes and the global file, so an agent cannot set the opt-out by writing one
func HasGitAttr(f, attr string) bool {
	return f != "" && strings.HasSuffix(
		GitOut(filepath.Dir(f), "-c", "core.attributesFile=/dev/null", "check-attr", "--source="+emptyTree, attr, "--", filepath.Base(f)),
		": "+attr+": set")
}
