package workspace

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// repo makes a git repo holding a tracked tracked.txt and an untracked new.txt
func repo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"add", "tracked.txt"}} {
		if args[0] == "add" {
			for _, f := range []string{"tracked.txt", "new.txt"} {
				if err := os.WriteFile(filepath.Join(dir, f), []byte("x\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
		}
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	return dir
}

func TestTracked(t *testing.T) {
	dir := repo(t)
	if !tracked(filepath.Join(dir, "tracked.txt")) {
		t.Error("tracked.txt does not count as tracked")
	}
	if tracked(filepath.Join(dir, "new.txt")) {
		t.Error("an untracked file counts as tracked")
	}
	outside := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(outside, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if tracked(outside) {
		t.Error("a file outside any repo counts as tracked")
	}
}

// on a filesystem that ignores case, a tracked file written under another case is still that file
func TestTrackedIgnoresCase(t *testing.T) {
	upper := filepath.Join(repo(t), "TRACKED.txt")
	if !Exists(upper) {
		t.Skip("the filesystem tells case apart")
	}
	if !tracked(upper) {
		t.Error("TRACKED.txt does not count as tracked.txt")
	}
}

// git that cannot run cannot say a file is untracked, so the file counts as tracked
func TestTrackedWithoutGit(t *testing.T) {
	f := filepath.Join(repo(t), "new.txt")
	t.Setenv("PATH", t.TempDir())
	if !tracked(f) {
		t.Error("a file counts as untracked when git cannot run")
	}
}
