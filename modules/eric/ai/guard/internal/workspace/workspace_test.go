package workspace

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUnderAndInTree(t *testing.T) {
	for _, tc := range []struct {
		p, root string
		want    bool
	}{
		{"/a/b", "/a", true}, {"/a", "/a", true}, {"/ab", "/a", false}, {"/b/a", "/a", false},
	} {
		if got := Under(tc.p, tc.root); got != tc.want {
			t.Errorf("Under(%q, %q) = %v", tc.p, tc.root, got)
		}
	}
	for _, tc := range []struct {
		p, folder string
		want      bool
	}{
		{"/r/.eric/scratch/x", ".eric/scratch", true}, {"/r/.eric/scratch", ".eric/scratch", true},
		{"/r/.eric/scratchy/x", ".eric/scratch", false}, {"/r/x.eric/scratch/y", ".eric/scratch", false},
	} {
		if got := InTree(tc.p, tc.folder); got != tc.want {
			t.Errorf("InTree(%q, %q) = %v", tc.p, tc.folder, got)
		}
	}
}

func TestFiles(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "f")
	if err := os.WriteFile(f, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "l")
	if err := os.Symlink(f, link); err != nil {
		t.Fatal(err)
	}
	if !IsFile(f) || IsDir(f) || !IsDir(dir) || !IsLink(link) || IsLink(f) || !Exists(link) || Exists(filepath.Join(dir, "x")) {
		t.Error("file predicates disagree with the files made")
	}
	if Real(link) != Real(f) || Real(filepath.Join(dir, "x")) != "" {
		t.Errorf("Real(link) = %q, Real(f) = %q", Real(link), Real(f))
	}
}
