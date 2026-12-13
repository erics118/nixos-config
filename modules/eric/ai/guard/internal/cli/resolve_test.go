package cli

import (
	"slices"
	"strings"
	"testing"
)

// a cobra-style tool: global -R before the subcommand, an unknown leading flag takes the next word
var ghLike = &Spec{
	Name: "gh", Interspersed: true, UnknownTakesValue: true,
	Options: []Option{{Names: []string{"-R", "--repo"}, Arity: 1, Inherited: true}, {Names: []string{"-h", "--help"}, Help: true, Inherited: true}},
	Sub: map[string]*Spec{
		"pr": {Sub: map[string]*Spec{
			"checkout": {Interspersed: true, Aliases: []string{"co"}, Options: []Option{{Names: []string{"-f", "--force"}}, {Names: []string{"-b", "--branch"}, Arity: 1}}},
			"comment":  {Interspersed: true, Options: []Option{{Names: []string{"-b", "--body"}, Arity: 1}}},
			"list":     {Interspersed: true, Aliases: []string{"ls"}},
		}},
		"auth": {Sub: map[string]*Spec{
			"status": {Interspersed: true, Options: []Option{{Names: []string{"-h", "--hostname"}, Arity: 1}, {Names: []string{"-t", "--show-token"}}, {Names: []string{"-a", "--active"}}}},
		}},
	},
}

// a git-style tool: long options abbreviate, the first operand after the global options is the subcommand
var gitLike = &Spec{
	Name:    "git",
	Options: []Option{{Names: []string{"-C"}, Arity: 1}, {Names: []string{"-c"}, Arity: 1}},
	Sub: map[string]*Spec{
		"reset": {Interspersed: true, Abbrev: true, Options: []Option{
			{Names: []string{"--hard"}}, {Names: []string{"--soft"}}, {Names: []string{"--mixed"}}, {Names: []string{"--merge"}},
			{Names: []string{"-q", "--quiet"}}}},
		"merge": {Interspersed: true, Abbrev: true, Options: []Option{
			{Names: []string{"-m", "--message"}, Arity: 1}, {Names: []string{"--abort"}}, {Names: []string{"--into-name"}, Arity: 1},
			{Names: []string{"-S", "--gpg-sign"}, Attached: true}}},
		"commit": {Interspersed: true, Abbrev: true, Options: []Option{
			{Names: []string{"-m", "--message"}, Arity: 1}, {Names: []string{"-n", "--no-verify"}}, {Names: []string{"--no-edit"}},
			{Names: []string{"-a", "--all"}}}},
	},
}

// a wrapper that stops at its first operand, as env and sudo do
var envLike = &Spec{Name: "env", Options: []Option{{Names: []string{"-u", "--unset"}, Arity: 1}, {Names: []string{"-i"}}}}

func words(s string) []string { return strings.Fields(s) }

func TestPath(t *testing.T) {
	for _, tc := range []struct {
		spec     *Spec
		argv     string
		path     string
		resolved bool
	}{
		{ghLike, "gh pr checkout 1", "gh pr checkout", true},
		{ghLike, "gh -R o/r pr checkout 1", "gh pr checkout", true},
		{ghLike, "gh --repo=o/r pr co 1", "gh pr checkout", true},
		{ghLike, "gh -Ro/r pr ls", "gh pr list", true},
		// an unknown flag before the subcommand takes the next word, so api is its value and the path is unknown
		{ghLike, "gh --body api pr merge 5", "gh", false},
		{ghLike, "gh pr frob", "gh pr", false},
		{gitLike, "git -C dir reset --hard", "git reset", true},
		{gitLike, "git -c a=b commit -m x", "git commit", true},
		// git aliases are not subcommands, so an unknown word leaves the path at git
		{gitLike, "git co main", "git", false},
		{envLike, "env -u X git push", "env", true},
	} {
		r := Resolve(tc.spec, words(tc.argv))
		if got := strings.Join(r.Path, " "); got != tc.path || r.Resolved != tc.resolved {
			t.Errorf("%q: path %q resolved %v, want %q %v", tc.argv, got, r.Resolved, tc.path, tc.resolved)
		}
	}
}

func TestIs(t *testing.T) {
	for _, tc := range []struct {
		spec *Spec
		argv string
		path []string
		want Match
	}{
		{ghLike, "gh pr co 1", []string{"gh", "pr", "checkout"}, Yes},
		{ghLike, "gh pr list", []string{"gh", "pr", "checkout"}, No},
		{ghLike, "gh --body api pr merge 5", []string{"gh", "pr", "merge"}, Maybe},
		{ghLike, "gh --body api pr merge 5", []string{"gh", "api"}, Maybe},
		{gitLike, "git co main", []string{"git", "commit"}, Maybe},
		{gitLike, "git reset --hard", []string{"git", "commit"}, No},
	} {
		if got := Resolve(tc.spec, words(tc.argv)).Is(tc.path...); got != tc.want {
			t.Errorf("%q Is %v: %v, want %v", tc.argv, tc.path, got, tc.want)
		}
	}
}

func TestHas(t *testing.T) {
	for _, tc := range []struct {
		spec  *Spec
		argv  string
		names []string
		want  Match
	}{
		{ghLike, "gh pr checkout --force 1", []string{"--force"}, Yes},
		{ghLike, "gh pr checkout 1 -f", []string{"--force"}, Yes},
		{ghLike, "gh -R o/r pr checkout -f 1", []string{"-f"}, Yes},
		{ghLike, "gh pr checkout -b x 1", []string{"--force"}, No},
		{ghLike, "gh auth status -at", []string{"--show-token"}, Yes},
		// -h is --hostname under auth status, so it takes t as its value
		{ghLike, "gh auth status -ht", []string{"--show-token"}, No},
		{ghLike, "gh auth status --show-token=false", []string{"-t"}, Yes},
		// a prefix never expands, since no option list is known complete: it could be any option it starts
		{gitLike, "git reset --har", []string{"--hard"}, Maybe},
		{gitLike, "git commit --no-verif -m x", []string{"--no-verify"}, Maybe},
		{gitLike, "git reset --m", []string{"--merge"}, Maybe},
		{gitLike, "git reset --har", []string{"--soft"}, No},
		// --into-nam could be --into-name and take --abort as its value
		{gitLike, "git merge --into-nam --abort", []string{"--abort"}, Maybe},
		{gitLike, "git merge --abor", []string{"--abort"}, Maybe},
		{gitLike, "git merge -m --abort feature", []string{"--abort"}, No},
		{gitLike, "git merge --abort", []string{"--abort"}, Yes},
		// an attached-only option does not take the next word
		{gitLike, "git merge -S --abort", []string{"--abort"}, Yes},
		{gitLike, "git reset -- --hard", []string{"--hard"}, No},
		// a global option is not the subcommand's option of the same name: git -C is not commit -C
		{gitLike, "git -C dir commit -m x", []string{"-C"}, No},
		{gitLike, "git -c a=b commit -m x", []string{"-c"}, No},
		// an option a group passes down is read wherever it sits
		{ghLike, "gh -R o/r pr list", []string{"--repo"}, Yes},
	} {
		if got := Resolve(tc.spec, words(tc.argv)).Has(tc.names...); got != tc.want {
			t.Errorf("%q Has %v: %v, want %v", tc.argv, tc.names, got, tc.want)
		}
	}
}

func TestValueAndOperands(t *testing.T) {
	r := Resolve(gitLike, words("git commit -m msg -a file1 file2"))
	if v, m := r.Value("--message"); v != "msg" || m != Yes {
		t.Errorf("value %q %v", v, m)
	}
	if !slices.Equal(r.Operands, []string{"file1", "file2"}) {
		t.Errorf("operands %v", r.Operands)
	}
	if r := Resolve(ghLike, words("gh -R o/r pr co 1")); !slices.Equal(r.PathWords, []int{0, 3, 4}) {
		t.Errorf("path words %v", r.PathWords)
	}
	// Last is the word that holds the value: the next word, or the option's own when attached
	r = Resolve(gitLike, words("git commit -m msg -amx --message=y"))
	var lasts []int
	for _, o := range r.Opts {
		lasts = append(lasts, o.Last)
	}
	if !slices.Equal(lasts, []int{3, 4, 4, 5}) {
		t.Errorf("last words %v", lasts)
	}
	if r := Resolve(gitLike, words("git reset HEAD -- a b")); !slices.Equal(r.Pathspecs, []string{"a", "b"}) || !slices.Equal(r.Operands, []string{"HEAD", "a", "b"}) {
		t.Errorf("pathspecs %v operands %v", r.Pathspecs, r.Operands)
	}
	r = Resolve(gitLike, words("git commit --message=a=b"))
	if v, _ := r.Value("-m"); v != "a=b" {
		t.Errorf("attached value %q", v)
	}
	r = Resolve(envLike, words("env -i -u X git push -f"))
	if !slices.Equal(r.Operands, []string{"git", "push", "-f"}) || r.End != 4 {
		t.Errorf("env operands %v end %d", r.Operands, r.End)
	}
	// Values is every value of the options named, in order, as sed runs each -e
	r = Resolve(gitLike, words("git commit -m a --message=b -a -mc"))
	if v := r.Values("-m", "--message"); !slices.Equal(v, []string{"a", "b", "c"}) {
		t.Errorf("values %v", v)
	}
}

// the greedy reading lets an unknown option take the next word where options stop at the first operand,
// so a wrapper sees both places its command may start
func TestGreedy(t *testing.T) {
	runner := &Spec{Name: "uv", Sub: map[string]*Spec{"run": {Options: []Option{{Names: []string{"--with"}, Arity: 1}}}}}
	for _, tc := range []struct {
		argv          string
		plain, greedy int
	}{
		{"uv run --with x rm f", 4, 4},
		{"uv run --frob rm f", 3, 4},
		{"uv run rm f", 2, 2},
		// the last letter of an unknown cluster may take the next word, as -Xe x
		{"uv run -Xe echo rm f", 3, 4},
		{"uv run -- rm f", 3, 3},
		{"uv run --with x -- rm f", 5, 5},
	} {
		if got := Resolve(runner, words(tc.argv)).End; got != tc.plain {
			t.Errorf("%q: command at %d, want %d", tc.argv, got, tc.plain)
		}
		if got := ResolveGreedy(runner, words(tc.argv)).End; got != tc.greedy {
			t.Errorf("%q greedy: command at %d, want %d", tc.argv, got, tc.greedy)
		}
	}
}

func TestHelp(t *testing.T) {
	for _, tc := range []struct {
		argv string
		want bool
	}{
		{"gh pr comment --help", true},
		{"gh --help", true},
		{"gh pr comment -h", true},
		// --body takes --help as its value, so this posts a comment
		{"gh pr comment 1 --body --help", false},
		// -h is --hostname under auth status
		{"gh auth status -h x", false},
		{"gh --body --help pr merge", false},
	} {
		if got := Resolve(ghLike, words(tc.argv)).Help(); got != tc.want {
			t.Errorf("%q Help %v, want %v", tc.argv, got, tc.want)
		}
	}
}

func TestPartial(t *testing.T) {
	p := &Spec{Name: "x", Partial: true, Interspersed: true, Options: Opts("-e:1 --file:1")}
	r := Resolve(p, words("x -r a"))
	if r.Has("-r") != Yes || !slices.Equal(r.Operands, []string{"a"}) {
		t.Errorf("-r a: has %v operands %v", r.Has("-r"), r.Operands)
	}
	r = Resolve(p, words("x -rie s f"))
	if v, m := r.Value("-e"); r.Has("-r") != Yes || r.Has("-i") != Yes || v != "s" || m != Yes || !slices.Equal(r.Operands, []string{"f"}) {
		t.Errorf("-rie s f: -r %v -i %v -e %q %v operands %v", r.Has("-r"), r.Has("-i"), v, m, r.Operands)
	}
	r = Resolve(p, words("x --verbose a"))
	if r.Has("--verbose") != Yes || !slices.Equal(r.Operands, []string{"a"}) || len(r.Unknown()) > 0 {
		t.Errorf("--verbose a: has %v operands %v unknown %v", r.Has("--verbose"), r.Operands, r.Unknown())
	}
	if v, m := Resolve(p, words("x --level=3 a")).Value("--level"); v != "3" || m != Yes {
		t.Errorf("--level=3: %q %v", v, m)
	}
	if got := Resolve(p, words("x --recur a")).Has("--recursive"); got != No {
		t.Errorf("--recur without Abbrev: %v", got)
	}
	abbrev := &Spec{Name: "x", Partial: true, Interspersed: true, Abbrev: true}
	if got := Resolve(abbrev, words("x --recur a")).Has("--recursive"); got != Maybe {
		t.Errorf("--recur with Abbrev: %v", got)
	}
	// a prefix is never expanded: --partial is rsync's own flag and also starts --partial-dir, and
	// getopt_long takes the exact flag, so the next word must stay an option or operand
	rsync := &Spec{Name: "rsync", Partial: true, Interspersed: true, Abbrev: true, Options: Opts("--partial-dir:1 --target-directory:1")}
	r = Resolve(rsync, words("rsync --partial --delete src/ dst/"))
	if r.Has("--delete") != Yes || r.Has("--partial-dir") != Maybe || !slices.Equal(r.Operands, []string{"src/", "dst/"}) {
		t.Errorf("--partial --delete: --delete %v, --partial-dir %v, operands %v", r.Has("--delete"), r.Has("--partial-dir"), r.Operands)
	}
	// an abbreviated value option answers maybe with no value, so a caller reading the value must fail closed
	if v, m := Resolve(rsync, words("rsync --target t a b")).Value("--target-directory"); v != "" || m != Maybe {
		t.Errorf("--target t: %q %v", v, m)
	}
}

func TestPartialGreedy(t *testing.T) {
	w := &Spec{Name: "w", Partial: true}
	for _, tc := range []struct {
		argv          string
		plain, greedy []string
	}{
		{"w --frob v cmd", []string{"v", "cmd"}, []string{"cmd"}},
		{"w -ab v cmd", []string{"v", "cmd"}, []string{"cmd"}},
		{"w -a cmd", []string{"cmd"}, nil},
	} {
		if got := Resolve(w, words(tc.argv)).Operands; !slices.Equal(got, tc.plain) {
			t.Errorf("%q: operands %v, want %v", tc.argv, got, tc.plain)
		}
		if got := ResolveGreedy(w, words(tc.argv)).Operands; !slices.Equal(got, tc.greedy) {
			t.Errorf("%q greedy: operands %v, want %v", tc.argv, got, tc.greedy)
		}
	}
}

func TestPlusAndEnv(t *testing.T) {
	bash := &Spec{Name: "bash", Partial: true, Plus: true, Options: Opts("-o:1 +o:1")}
	r := Resolve(bash, words("bash +x -o pipefail s.sh a"))
	if v, m := r.Value("-o"); r.Has("+x") != Yes || v != "pipefail" || m != Yes || !slices.Equal(r.Operands, []string{"s.sh", "a"}) || r.End != 4 {
		t.Errorf("bash: +x %v -o %q %v operands %v end %d", r.Has("+x"), v, m, r.Operands, r.End)
	}
	// +s turns -s off, so it is not -s
	if got := Resolve(bash, words("bash +s s.sh")).Has("-s"); got != No {
		t.Errorf("bash +s: -s %v", got)
	}
	env := &Spec{Name: "env", Partial: true, Env: true, Options: Opts("-C:1")}
	r = Resolve(env, words("env -C /t A=1 B=2 rg x"))
	if v, m := r.Value("-C"); v != "/t" || m != Yes || !slices.Equal(r.Operands, []string{"rg", "x"}) || r.End != 5 {
		t.Errorf("env: -C %q %v operands %v end %d", v, m, r.Operands, r.End)
	}
}
