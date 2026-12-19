package shell

import (
	"slices"
	"strings"
	"testing"

	"mvdan.cc/sh/v3/syntax"
)

// the walk itself, not the fallback for calls it misses, must reach a call inside each construct
func TestWalkReachesEveryCall(t *testing.T) {
	for _, src := range []string{
		"if rm f; then rm f; elif rm f; then rm f; else rm f; fi",
		"while rm f; do rm f; done", "until rm f; do rm f; done",
		"for x in $(rm f); do rm f; done", "for ((i = 0; i < 1; i++)); do rm f; done",
		"case $(rm f) in a) rm f ;; esac", "f() { rm f; }", "time rm f", "! rm f", "rm f &",
		"[[ -n $(rm f) ]]", "(( $(rm f) ))", "coproc rm f", "{ rm f; } > out", "(rm f)",
		"rm f | cat", "cat | rm f", "x=$(rm f)", "local x=$(rm f)", "export x=$(rm f)",
		"echo <(rm f)", "echo $(rm f) > $(rm f)", "cat <<EOF\n$(rm f)\nEOF", "eval 'rm f'", "bash -c 'rm f'",
	} {
		w := walker{visited: map[*syntax.CallExpr]bool{}}
		if err := w.file(src, newState("/repo"), 0); err != nil {
			t.Errorf("%q: %v", src, err)
			continue
		}
		if w.missed > 0 {
			t.Errorf("%q: the walk missed %d calls", src, w.missed)
		}
		if !slices.ContainsFunc(w.calls, func(c Call) bool { return c.Program() == "rm" }) {
			t.Errorf("%q: no rm call collected", src)
		}
	}
}

func TestWalkFollowsDirectories(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{"cd sub && rm f", "/repo/sub"},
		{"cd sub; cd ..; rm f", "/repo"},
		{"(cd sub); rm f", "/repo"},
		{"pushd sub; popd; rm f", "/repo"},
		{"d=sub; cd $d; rm f", "/repo/sub"},
		{"cd $d; rm f", ""},
		{"true || cd sub; rm f", ""},
		{"if true; then cd sub; fi; rm f", ""},
		{"eval cd sub; rm f", "/repo/sub"},
		{"bash -c 'cd sub'; rm f", "/repo"},
		{"env -C sub rm f", "/repo/sub"},
		{"env -C a -C b rm f", "/repo/b"},
		{"cd /tmp && rm f", "/tmp"},
		{"false && cd sub; rm f", ""},
		{"git status && cd sub && rm f", "/repo/sub"},
		{"if false; then cd sub; else rm f; fi", "/repo"},
		{"f() { cd sub; }; f; rm f", "/repo/sub"},
		{"cd sub & rm f", "/repo"},
		{"cd /tmp; cd /; cd -; rm f", "/tmp"},
		{"cd -LP sub; rm f", "/repo/sub"},
		{"d=.; read d; cd $d; rm f", ""},
		{"pushd sub; false || pushd ..; popd; rm f", ""},
	} {
		calls, err := parseCalls(tc.src, "/repo")
		if err != nil {
			t.Fatalf("%q: %v", tc.src, err)
		}
		i := slices.IndexFunc(calls, func(c Call) bool { return c.Program() == "rm" })
		if i < 0 {
			t.Fatalf("%q: no rm call", tc.src)
		}
		if got := calls[i].Dir; got != tc.want {
			t.Errorf("%q: rm runs in %q, want %q", tc.src, got, tc.want)
		}
	}
}

// a loop over literal words runs each value as its own program, and a tilde path in a variable names one.
// a name the walk cannot read says which word it is and why
func TestHiddenName(t *testing.T) {
	const unread = "holds a value the guard cannot read"
	for _, tc := range []struct{ src, runs, want string }{
		{"for p in naive graceful; do ./$p > $p.out; done", "./graceful", ""},
		{`for cxx in "clang++ -stdlib=libc++" arm-none-eabi-g++; do echo | $cxx -std=c++26 -E -; done`, "clang++", ""},
		{"T=~/.agents/bin/pdf-text.sh; $T -s file.pdf 4 6", "/.agents/bin/pdf-text.sh", ""},
		{"x=$(which rm); $x f", "", "`$x`: $x " + unread},
		{"read x; $x f", "", "`$x`: $x " + unread},
		{"for x in $(ls); do $x f; done", "", "`$x`: $x " + unread},
		{`c=ls; eval "c=\$(date)"; $c f`, "", "`$c`: $c " + unread},
		{"$X rm f", "", "`$X`: $X is not set in this command, and each Bash call is a new shell"},
		// a var set only after a cd holds its value or is empty, and the call is walked under each
		{"cd sub && c=ls; $c f", "ls", ""},
		{"cd sub && c=echo; $c rm -rf x", "rm", ""},
		{"x=; $x rm f", "rm", ""},
		// a default or alternate value is one the expansion may hold
		{"x=${y:-rm}; $x f", "rm", "`$x`: $x " + unread},
		{"x=${y:=rm}; $x f", "rm", "`$x`: $x " + unread},
		{"x=${y:+rm}; $x f", "rm", ""},
		{"${y:-rm} f", "rm", "`${y:-rm}`: $y is not set in this command"},
		{"y=; ${y:-rm} f", "rm", ""},
		{"cd sub && c=ls; ${c:-rm} f", "rm", ""},
		{"$(echo rm) f", "", "`$(echo rm)`: it comes from the output of $(...)"},
		{`f() { "$@"; }; f rm x`, "", "`\"$@\"`: $@ is an argument or special parameter"},
		{"r*m f", "", "`r*m`: it has a glob or a brace"},
	} {
		calls, err := parseCalls(tc.src, "/repo")
		if err != nil {
			t.Fatalf("%q: %v", tc.src, err)
		}
		i := slices.IndexFunc(calls, func(c Call) bool { return c.Hidden == hiddenName })
		switch {
		case tc.want == "" && i >= 0:
			t.Errorf("%q: hidden name: %s", tc.src, calls[i].Detail)
		case tc.want != "" && (i < 0 || !strings.Contains(calls[i].Detail, tc.want)):
			t.Errorf("%q: got %v, want a hidden name with %q", tc.src, calls, tc.want)
		case tc.runs != "" && !slices.ContainsFunc(calls, func(c Call) bool { return strings.HasSuffix(At(c.Argv, 0), tc.runs) }):
			t.Errorf("%q: no call runs %s", tc.src, tc.runs)
		}
	}
}

// each loop walks its body twice, so nested loops would take exponential time without a budget
func TestNestedLoopsHitBudget(t *testing.T) {
	src := strings.Repeat("for x in a; do ", 40) + "true" + strings.Repeat("; done", 40)
	if _, err := parseCalls(src, "/repo"); err == nil || !strings.Contains(err.Error(), "statements") {
		t.Fatalf("got %v, want a budget error", err)
	}
}

// a branch that may run leaves every directory it could have chosen, so a search can still see a root among them
func TestBranchKeepsPossibleDirs(t *testing.T) {
	calls, err := parseCalls("true || cd /; rm f", "/repo")
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(calls, func(c Call) bool { return c.Program() == "rm" })
	if got := calls[i].Dirs(); !slices.Equal(got, []string{"/", "/repo"}) {
		t.Fatalf("rm may run in %q, want / and /repo", got)
	}
}
