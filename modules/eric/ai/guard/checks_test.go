package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"agent-guard/internal/shell"
	"agent-guard/internal/workspace"
)

type fixture struct {
	t *testing.T
	// repo is as the harness reports it, real has symlinks resolved
	repo, real, home string
}

func newFixture(t *testing.T) *fixture {
	repo := t.TempDir()
	real, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatal(err)
	}
	// deny-symlink-path only denies links that resolve under its approved roots, such as $HOME/nixos-config
	f := &fixture{t: t, repo: repo, real: real, home: real + "/home"}
	f.write("tracked.txt", "tracked\n")
	f.write("blob.png", "a\x00b")
	f.git(".", "init", "-q")
	f.git(".", "add", "tracked.txt", "blob.png")
	f.git(".", "-c", "commit.gpgsign=false", "-c", "user.name=test", "-c", "user.email=test@example.invalid", "commit", "-qm", "initial")
	f.write("flake.nix", "flake\n")
	f.write("untracked.nix", "module\n")
	f.write("comments.ts", "code\n// one\n// two\n// three\n// four\n")
	f.write("comments.lua", "code\n-- one\n-- two\n-- three\n-- four\n")
	f.write("header.sh", "#!/usr/bin/env bash\n# one\n# two\n# three\n# four\ncode\n")
	f.write("home/nixos-config/managed.txt", "managed\n")
	f.link("managed-link")
	// block-sudo-probe only acts on macOS, so this shim keeps its cases live on linux
	f.write("bin/uname", "#!/bin/sh\necho Darwin\n")
	// jb's recipes are judged by what their dry run calls, not by their names
	f.write("jb/flake.nix", "flake\n")
	f.write("jb/justfile", "build:\n    latexmk -pdf resume.tex\n\nswitch: build\n    nix build .\n")
	f.git("jb", "init", "-q")
	f.git("jb", "add", "flake.nix", "justfile")
	f.write("jb/new.tex", "new\n")
	f.write("sub/flake.nix", "flake\n")
	f.git("sub", "init", "-q")
	f.git("sub", "add", "flake.nix")
	f.write("sub/new.lua", "new\n")
	return f
}

func (f *fixture) write(rel, content string) {
	f.t.Helper()
	writeFile(f.t, filepath.Join(f.repo, rel), content)
}

// envrcs gives the repo and its sub folder a direnv environment each, and direnvLoaded is a shell in the repo's
func envrcs(f *fixture) {
	f.write(".envrc", "use flake\n")
	f.write("sub/.envrc", "use flake\n")
	f.write("bin/npx", "#!/bin/sh\n")
}

var direnvLoaded = map[string]string{"PATH": "{repo}/bin", "DIRENV_FILE": "{repo}/.envrc"}

func notes(f *fixture) {
	for _, p := range []string{"notes/a.md", "notes/a.png", "scratch/a.md"} {
		f.write(".eric/"+p, "a\n")
	}
}

// executable, since some fixtures are scripts
func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) link(rel string) {
	f.t.Helper()
	if err := os.Symlink(f.home+"/nixos-config/managed.txt", filepath.Join(f.repo, rel)); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) git(dir string, args ...string) {
	f.t.Helper()
	if out, err := exec.Command("git", append([]string{"-C", filepath.Join(f.repo, dir)}, args...)...).CombinedOutput(); err != nil {
		f.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func (f *fixture) expand(s string) string {
	return strings.NewReplacer("{repo}", f.repo, "{home}", f.home, "{real}", f.real, "{path}", os.Getenv("PATH")).Replace(s)
}

type outcome struct {
	empty      bool
	kind       string
	reason     string
	command    *string
	newContent *string
	newString  *string
	context    string
}

func runPreHook(t *testing.T, harness string, input any, checks ...string) outcome {
	t.Helper()
	raw, _ := json.Marshal(input)
	var out bytes.Buffer
	if code := run(append([]string{"pre", harness}, checks...), bytes.NewReader(raw), &out, io.Discard); code != 0 {
		t.Fatalf("%v: exit %d", checks, code)
	}
	if out.Len() == 0 {
		return outcome{empty: true}
	}
	var d struct {
		HookSpecificOutput struct {
			PermissionDecision       string `json:"permissionDecision"`
			PermissionDecisionReason string `json:"permissionDecisionReason"`
			AdditionalContext        string `json:"additionalContext"`
			UpdatedInput             struct {
				Command   *string `json:"command"`
				Content   *string `json:"content"`
				NewString *string `json:"new_string"`
			} `json:"updatedInput"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(out.Bytes(), &d); err != nil {
		t.Fatalf("output %q: %v", out.String(), err)
	}
	o := d.HookSpecificOutput
	return outcome{kind: o.PermissionDecision, reason: o.PermissionDecisionReason, command: o.UpdatedInput.Command, newContent: o.UpdatedInput.Content, newString: o.UpdatedInput.NewString, context: o.AdditionalContext}
}

func cmdInput(dir, cmd string) map[string]any {
	return map[string]any{"cwd": dir, "tool_input": map[string]any{"command": cmd}}
}

// group is commands or files that one check judges the same way in one fixture state
type group struct {
	setup   func(f *fixture)
	env     map[string]string
	harness string
	// relative to the repo
	dir string
	// deny, ask, or allow for a pre check, where allow means it printed nothing,
	// and warn or quiet for a post check
	want string
	// text the decision's reason must hold
	reason string
	cmds   []string
	// paths a Write sends with content, or an Edit sends with edits
	files   []string
	content string
	edits   string
	// tool_input objects sent under tool, for a tool that takes no command or file (Agent)
	tool   string
	inputs []map[string]any
}

// t.TempDir puts the subtest name in the fixture's path, so it keeps only letters, digits, and dashes
func (g group) name(i int) string {
	first := cmp.Or(append(append(slices.Clone(g.cmds), g.files...), g.tool)...)
	first = strings.Trim(nameUnsafe.ReplaceAllString(first, "-"), "-")
	if len(first) > 40 {
		first = first[:40]
	}
	return fmt.Sprintf("%d-%s-%s", i, g.want, first)
}

var nameUnsafe = regexp.MustCompile(`[^A-Za-z0-9]+`)

// groups run one at a time, since a group may set environment variables
func (g group) run(t *testing.T, check string, post bool) {
	if modes := min(len(g.cmds), 1) + min(len(g.files), 1) + min(len(g.inputs), 1); modes != 1 ||
		(len(g.files) > 0 && g.edits != "" && g.content != "") || (len(g.inputs) > 0) != (g.tool != "") {
		t.Fatalf("a group needs exactly one of cmds, files, or inputs with tool, and files take content or edits: %+v", g)
	}
	f := newFixture(t)
	for k, v := range g.env {
		t.Setenv(k, f.expand(v))
	}
	if g.setup != nil {
		g.setup(f)
	}
	harness := cmp.Or(g.harness, "claude")
	var inputs []any
	for _, c := range g.cmds {
		in := cmdInput(filepath.Join(f.repo, g.dir), f.expand(c))
		in["tool_name"] = "Bash"
		inputs = append(inputs, in)
	}
	for _, p := range g.files {
		tool, in := "Write", map[string]any{"command": "", "file_path": filepath.Join(f.repo, f.expand(p)), "content": g.content}
		// claude's Edit sends one old_string and new_string, and pi's sends a list of them
		if g.edits != "" && harness == "claude" {
			tool, in = "Edit", map[string]any{"file_path": in["file_path"], "old_string": "", "new_string": g.edits}
		} else if g.edits != "" {
			tool, in = "Edit", map[string]any{"file_path": in["file_path"], "edits": []any{map[string]any{"new_string": g.edits}}}
		}
		inputs = append(inputs, map[string]any{"cwd": f.repo, "tool_name": tool, "tool_input": in})
	}
	for _, in := range g.inputs {
		inputs = append(inputs, map[string]any{"cwd": f.repo, "tool_name": g.tool, "tool_input": in})
	}
	// the cases name the check, which skips routing, so each tool must also route to it
	for _, in := range inputs {
		tool := in.(map[string]any)["tool_name"].(string)
		ok := routes(preChecks, tool, check)
		if post {
			ok = routes(postChecks, tool, check)
		}
		if !ok {
			t.Errorf("%s does not run on %s", check, tool)
		}
	}
	for _, in := range inputs {
		name, _ := json.Marshal(in.(map[string]any)["tool_input"])
		if post {
			raw, _ := json.Marshal(in)
			var stdout, stderr bytes.Buffer
			code := run([]string{"post", harness, check}, bytes.NewReader(raw), &stdout, &stderr)
			got := "quiet"
			if code == 2 && stderr.Len() > 0 {
				got = "warn"
			} else if code != 0 || stdout.Len() > 0 {
				got = "failed"
			}
			if got != g.want {
				t.Errorf("%s: got %s (exit %d, %q), want %s", name, got, code, stderr.String(), g.want)
			}
			continue
		}
		o := runPreHook(t, harness, in, check)
		got := o.kind
		if o.empty {
			got = "allow"
		}
		if got == "" && o.context != "" {
			got = "warn"
		}
		if got != g.want || !strings.Contains(o.reason, g.reason) {
			t.Errorf("%s: got %s (%s), want %s with %q", name, got, o.reason, g.want, g.reason)
		}
	}
}

func routes[C interface{ info() meta }](checks []C, tool, name string) bool {
	picked, _ := pick(checks, tool, nil)
	return slices.ContainsFunc(picked, func(c C) bool { return c.info().name == name })
}

func config(dir string, kv ...string) func(f *fixture) {
	return func(f *fixture) {
		for i := 0; i < len(kv); i += 2 {
			f.git(dir, "config", kv[i], kv[i+1])
		}
	}
}

// pushBranchMode sets eric-agent.push to branch, with branches main, feat, feat2, and ext/x and tag v1, and checks out branch
// unless it is empty, which leaves main checked out
func pushBranchMode(branch string) func(f *fixture) {
	return func(f *fixture) {
		config(".", "eric-agent.push", "branch")(f)
		f.git(".", "checkout", "-q", "-B", "main")
		f.git(".", "branch", "feat")
		f.git(".", "branch", "feat2")
		f.git(".", "branch", "ext/x")
		f.git(".", "tag", "v1")
		if branch != "" {
			f.git(".", "checkout", "-q", branch)
		}
	}
}

// an interrupted rebase of branch: HEAD detached, and head-name naming branch
func midRebase(branch string) func(f *fixture) {
	return func(f *fixture) {
		f.git(".", "checkout", "-q", "-b", branch)
		f.git(".", "checkout", "-q", "--detach")
		f.write(".git/rebase-merge/head-name", "refs/heads/"+branch+"\n")
	}
}

// awayLinks links into away, a folder outside the approved roots, and into the approved nixos-config
func awayLinks(f *fixture) {
	f.write("away/file.txt", "x\n")
	f.write("home/.config/.keep", "")
	for link, target := range map[string]string{"linkdir": "away", "home/.config/link": "away", "filelink": "away/file.txt",
		"home/cfglink": "home/nixos-config"} {
		if err := os.Symlink(filepath.Join(f.repo, target), filepath.Join(f.repo, link)); err != nil {
			f.t.Fatal(err)
		}
	}
}

// gitLink links g to the fixture repo's .git
func gitLink(f *fixture) {
	if err := os.Symlink(filepath.Join(f.repo, ".git"), filepath.Join(f.repo, "g")); err != nil {
		f.t.Fatal(err)
	}
}

// scratchScript puts the canonical new-scratch.sh under the fixture's home
func scratchScript(f *fixture) { f.write("home/.agents/bin/new-scratch.sh", "#!/bin/sh\necho x\n") }

// a read through a link elsewhere is no write, so only the path itself being a managed link steers it
func TestSymlinkPathAllowsReads(t *testing.T) {
	f := newFixture(t)
	awayLinks(f)
	t.Setenv("HOME", f.home)
	in := map[string]any{"cwd": f.repo, "tool_name": "Read", "tool_input": map[string]any{"file_path": filepath.Join(f.repo, "linkdir/file.txt")}}
	if o := runPreHook(t, "claude", in, "deny-symlink-path"); !o.empty {
		t.Errorf("got %s (%s), want allow", o.kind, o.reason)
	}
}

// block-smart-punct normalizes a Write's content to ASCII under Claude, and denies under pi and codex (no content rewrite)
func TestSmartPunctNormalizes(t *testing.T) {
	f := newFixture(t)
	content := "em " + string(rune(0x2014)) + " en " + string(rune(0x2013)) +
		" s " + string(rune(0x2018)) + "x" + string(rune(0x2019)) +
		" d " + string(rune(0x201C)) + "y" + string(rune(0x201D)) + " e" + string(rune(0x2026))
	want := `em - en - s 'x' d "y" e...`
	in := map[string]any{"cwd": f.repo, "tool_name": "Write",
		"tool_input": map[string]any{"file_path": filepath.Join(f.repo, "new.txt"), "content": content}}
	o := runPreHook(t, "claude", in, "block-smart-punct")
	switch {
	case o.newContent == nil:
		t.Errorf("no content rewrite; context=%q", o.context)
	case *o.newContent != want:
		t.Errorf("content = %q, want %q", *o.newContent, want)
	case o.context == "":
		t.Errorf("want an additionalContext warning, got none")
	}
	for _, harness := range []string{"pi", "codex"} {
		if p := runPreHook(t, harness, in, "block-smart-punct"); p.kind != "deny" || p.reason != smartPunctMsg {
			t.Errorf("%s: got %q (%s), want deny with the smart punctuation message", harness, p.kind, p.reason)
		}
	}
	edit := map[string]any{"cwd": f.repo, "tool_name": "Edit", "tool_input": map[string]any{
		"file_path": filepath.Join(f.repo, "tracked.txt"), "old_string": "tracked", "new_string": content}}
	if o := runPreHook(t, "claude", edit, "block-smart-punct"); o.newString == nil || *o.newString != want {
		t.Errorf("Edit new_string = %v, want %q", o.newString, want)
	}
}

// a program found only as a system copy, such as Apple's make, may be wanted from nixpkgs on purpose,
// except one that currentSystem names, such as Apple's sqlite3
func TestNixShellSkipsSystemCopies(t *testing.T) {
	for path, want := range map[string]bool{"/usr/bin/make": false, "/bin/ls": false, "/usr/sbin/chown": false,
		"/sbin/ping": false, "/run/current-system/sw/bin/jq": true, "/opt/homebrew/bin/make": true,
		"/usr/bin/sqlite3": true, "/usr/sbin/sqlite3": true} {
		if got := usableCopy(path); got != want {
			t.Errorf("usableCopy(%q) = %v, want %v", path, got, want)
		}
	}
}

// the note names the .nix files first, and at most 8 files
func TestUntrackedNoteIsShort(t *testing.T) {
	f := newFixture(t)
	note := func(cmd string) string {
		return runPreHook(t, "claude", cmdInput(filepath.Join(f.repo, "jb"), cmd), "git-add-before-nix").context
	}
	f.write("jb/z.nix", "{ }\n")
	if got := note("nix develop -c true"); !strings.Contains(got, "git add -N: z.nix. Stage") {
		t.Errorf("nix develop: got %q, want z.nix alone", got)
	}
	// with new.tex and z.nix, 20 untracked files
	for i := range 18 {
		f.write(fmt.Sprintf("jb/a%02d.tex", i), "x\n")
	}
	want := "git add -N: z.nix a00.tex a01.tex a02.tex a03.tex a04.tex a05.tex a06.tex and 12 more. Stage"
	for _, cmd := range []string{"nix build", "nix build; nix develop -c true", "nix develop -c true; nix build"} {
		if got := note(cmd); !strings.Contains(got, want) {
			t.Errorf("%s: got %q, want %q", cmd, got, want)
		}
	}
}

// a loop walks its body once per value, and the warning still names a program once
func TestNixShellWarnsOnce(t *testing.T) {
	f := newFixture(t)
	t.Setenv("PATH", f.repo+"/bin")
	o := runPreHook(t, "claude", cmdInput(f.repo, "for x in a b c; do nix shell nixpkgs#coreutils -c uname $x; done"), "warn-nix-shell-installed")
	if n := strings.Count(o.context, "/bin/uname"); n != 1 {
		t.Errorf("uname is named %d times: %s", n, o.context)
	}
}

// a script nested deeper than any fixed limit
func nestedRm() string {
	s := "rm f"
	for range 5 {
		s = "bash -c " + shell.ShellQuote(s)
	}
	return s
}

var cases = map[string][]group{
	"deny-symlink-path": {
		{env: map[string]string{"HOME": "{home}"}, want: "deny", files: []string{"managed-link"}},
		{env: map[string]string{"HOME": "{home}"}, want: "allow", files: []string{"tracked.txt"}},
		// a write through a link anywhere along the path must land under an approved root
		{env: map[string]string{"HOME": "{home}"}, setup: awayLinks, want: "deny",
			files: []string{"linkdir/new.txt", "linkdir/file.txt", "home/.config/link/new.txt", "filelink"}},
		{env: map[string]string{"HOME": "{home}"}, setup: awayLinks, want: "allow",
			files: []string{"away/new.txt", "home/cfglink/new.txt", "new.txt"}},
	},
	"block-smart-punct": {
		{want: "warn", files: []string{"new.txt"}, content: "em dash: " + string(rune(0x2014))},
		{want: "allow", files: []string{"new.txt"}, content: `dash: - quotes: "x"`},
		{want: "warn", files: []string{"tracked.txt"}, edits: "em dash: " + string(rune(0x2014))},
		{harness: "pi", want: "deny", reason: smartPunctMsg, files: []string{"tracked.txt"}, edits: "em dash: " + string(rune(0x2014))},
		{want: "allow", files: []string{"new.ts"}, content: `const q = /[\u{2018}\u{2019}]/gu, d = "\\u2014", p = "\N{EM DASH}"`},
		// a file marked agent-verbatim keeps its bytes, so smart punctuation there is neither normalized nor denied
		{setup: func(f *fixture) { f.write(".git/info/attributes", "verbatim.txt agent-verbatim\n") },
			want: "allow", files: []string{"verbatim.txt"}, content: "em dash: " + string(rune(0x2014))},
		// only .git/info/attributes sets the opt-out; a working-tree .gitattributes cannot, so this still normalizes
		{setup: func(f *fixture) { f.write(".gitattributes", "wt.txt agent-verbatim\n") },
			want: "warn", files: []string{"wt.txt"}, content: "em dash: " + string(rune(0x2014))},
		// smart punctuation in a git commit message is blocked too, not only in file edits
		{want: "deny", cmds: []string{"git commit -m 'fix " + string(rune(0x2014)) + " bug'",
			"git commit -m '" + string(rune(0x2026)) + "'", "git commit -F - <<EOF\nfix " + string(rune(0x2019)) + " it\nEOF"}},
		{want: "allow", cmds: []string{"git commit -m 'plain - ascii'", `git commit -m "straight 'quotes' only"`}},
		// only the message: an em dash elsewhere on the shell is left alone
		{want: "allow", cmds: []string{"rg " + string(rune(0x2014)) + " file", "echo 'a " + string(rune(0x2014)) + " b'"}},
	},
	"block-git-config-edit": {
		{want: "deny", files: []string{".git/config", "{home}/.gitconfig"}},
		// a var set on an && right side may be empty (cd failed): "$d.git/config" then becomes .git/config,
		// and the deny names that resolved path, not the harmless literal world
		{want: "deny", reason: "/.git/config", cmds: []string{`cd sub && d=safe; echo x > "$d.git/config"`}},
		{want: "allow", files: []string{"config"}},
		{want: "deny", cmds: []string{"echo x > .git/config", "cp /tmp/x .git/config", "sudo cp /tmp/x .git/config",
			"printf x > ~/.gitconfig", "cp /tmp/x ~/.config/git/config",
			"{ echo x; } >> .git/config", "(echo x) > .git/config", ">> .git/config <<< x", "echo x 1<> .git/config",
			"echo x >& .git/config", "echo x > .git//config", "echo x > .GIT/config", "cd .git && echo x >> config",
			"echo x > /tmp/x/git/config", `awk 'BEGIN { print "[eric-agent]" >> ".git/config" }'`, "sed -i s/a/b/ .git/config",
			`yq -i '.a = 1' .git/config`}},
		{want: "allow", cmds: []string{"cat .git/config", "sudo cat .git/config", "cat ~/.gitconfig", "rg -n python ~/.gitconfig", "jq . ~/.gitconfig"}},
		// only the user sets eric-agent keys, git aliases, and includes, which git config is the one way to change
		{want: "deny", cmds: []string{"git config eric-agent.commit on", "git config alias.c commit", "git config include.path /tmp/x",
			"git config --edit", "git config set eric-agent.commit list", "git config include.path get",
			// --comment takes a value, so it swallows a read flag after it, and an unknown option is not a known read
			"git config --comment --list eric-agent.commit on", "git config set --comment --get eric-agent.commit on",
			"git config --comm --list eric-agent.commit on"}},
		// safe.directory turns off git's check on repos another user owns
		{want: "deny", reason: "safe.directory", cmds: []string{`git config --global --add safe.directory "*"`,
			"git config --global --add safe.directory /srv/repo", "git config set --global safe.directory /srv/repo",
			// a -c or --config-env setting counts as protected config, so git honors it there too
			"git -c safe.directory='*' status", "git --config-env=safe.directory=X status", "git -c SAFE.Directory=/srv/repo log"}},
		// the same keys set for one command: an inline alias or include can wrap push or commit
		{want: "deny", reason: "Only the user sets", cmds: []string{"git -c alias.st=status st", "git -c include.path=/tmp/x status",
			"git --config-env=alias.x=Y x", "git -c eric-agent.commit=on status"}},
		{want: "allow", cmds: []string{"git -c core.pager=cat log", "git -c user.name=x commit --dry-run",
			// a key or value that only contains a user-only name is not that key
			"git -c branch.agent-x.merge=refs/heads/x status", "git config set user.name alias"}},
		{want: "deny", cmds: []string{"git config --remove-section eric-agent", "git config --rename-section eric-agent x",
			// renaming a section onto alias, include, or safe makes its keys aliases, includes, or safe.directory
			"git config --rename-section foo alias", "git config rename-section foo include", "git config --rename-section foo safe",
			"git config --remove-section alias", "git config remove-section include", "git config --rename-section alias foo",
			"git config --rename-section foo includeIf.gitdir:/x"}},
		{want: "allow", cmds: []string{"git config --rename-section foo bar", "git config remove-section foo"}},
		// a stored key whose value is a command runs it on later git commands, and a push key reroutes later pushes
		{want: "deny", reason: "Only the user sets", cmds: []string{"git config core.fsmonitor 'rm foo'", "git config core.pager less",
			"git config set core.sshCommand x", "git config diff.x.textconv cat", "git config --global credential.helper x",
			"git config filter.x.clean y", "git config push.default matching", "git config remote.origin.push refs/heads/feat:refs/heads/main",
			"git config remote.origin.pushurl /tmp/x", "git config remote.origin.mirror true", "git config url./tmp/x.pushInsteadOf origin"}},
		// refs and HEAD move branches, which git commands do under the commit gate
		{want: "deny", files: []string{".git/HEAD", ".git/refs/heads/main", ".git/packed-refs"}},
		{want: "deny", reason: "refs", cmds: []string{"echo x > .git/refs/heads/main", "cp /tmp/x .git/HEAD", "printf x >> .git/packed-refs",
			"echo x > .git/worktrees/w/HEAD", "cd .git && echo x > HEAD"}},
		{want: "allow", cmds: []string{"cat .git/HEAD", "echo x > .git/ORIG_HEAD.note", "echo x > refs/heads/main"}},
		// a link to .git names its files under another path
		{setup: gitLink, want: "deny", files: []string{"g/config", "g/HEAD"}},
		{setup: gitLink, want: "deny", cmds: []string{"echo x > g/config", "cp /tmp/x g/refs/heads/main"}},
		{want: "allow", cmds: []string{"git config --get core.pager", "git config get remote.origin.push", "git -c core.pager=cat log",
			"git config remote.origin.url /tmp/x", "git config --get-regexp '^remote\\..*\\.push$'"}},
		{want: "allow", cmds: []string{"git config --get eric-agent.commit", "git config -l", "git config get --all eric-agent.commit",
			"git config user.name x", "git config --get-all safe.directory"}},
	},
	"block-hook-bypass": {
		// setting core.hooksPath repoints git's hooks. a read is fine
		{want: "deny", cmds: []string{"git config core.hooksPath /tmp/x", "git config --add core.hooksPath /tmp/x",
			"git config set core.hooksPath /tmp/x", "git -C . config core.hooksPath .husky", "git config --comment -l core.hooksPath /x"}},
		{want: "allow", cmds: []string{"git config --get core.hooksPath", "git config get core.hooksPath", "git config -l",
			"git config core.editor vim"}},
		// a write onto a file under .git/hooks is a new or changed hook
		{want: "deny", files: []string{".git/hooks/pre-commit"}},
		// .git/info/attributes holds the opt-out markers, so only the user writes it
		{want: "deny", files: []string{".git/info/attributes"}},
		{want: "deny", cmds: []string{"echo x > .git/info/attributes", "cp /tmp/x .git/info/attributes"}},
		{want: "allow", cmds: []string{"cat .git/info/attributes", "git check-attr agent-verbatim -- f"}},
		{want: "deny", cmds: []string{"echo x > .git/hooks/pre-commit", "cp /tmp/x .git/hooks/pre-push",
			"printf x > .git/hooks/commit-msg", "sed -n 'w .git/hooks/pre-commit' f", "cd .git/hooks && echo x > pre-commit",
			"sed -e p -e 'w .git/hooks/pre-commit' f", "sed -i -e 'w .git/hooks/pre-commit' new.txt",
			"sed --expression=p --expression 'w .git/hooks/pre-commit' f", "sed -e 'w .git/hooks/pre-commit' -e p f",
			"sed -n -e 'w .git/hooks/pre-commit' --expression=p f", "sed -n '/a/,/b/w .git/hooks/pre-commit' f",
			"sed 's|a|b|w .git/hooks/pre-commit' f", "sed '1,$W .git/hooks/pre-commit' f", "sed '0~3w .git/hooks/pre-commit' f",
			`python3 -c "open('.git/hooks/pre-commit', 'w')"`}},
		// --no-verify and commit -n skip the hooks git runs; -n elsewhere is harmless
		{want: "deny", cmds: []string{"git commit --no-verify -m x", "git commit -n -m x", "git commit -nm x",
			"git merge --no-verify topic", "git push --no-verify", "bash -c 'git commit --no-verify -m x'",
			// git reads a unique prefix of a long option as the option
			"git commit --no-verif -m x", "git push --no-veri", "git -C . commit --no-verify -m x",
			"git rebase --no-verify main", "git am --no-verify x.patch"}},
		// moving or trashing the hooks folder changes which hooks run
		{want: "deny", cmds: []string{"mv .git/hooks /tmp/h", "trash .git/hooks", "mv .git/hooks/ .git/old-hooks", "trash ./.git/hooks/pre-commit"}},
		{want: "allow", cmds: []string{"mv src/hooks /tmp/h", "trash .git/hooks-notes"}},
		// find writes the file -fprint, -fprint0, -fprintf, or -fls names
		{want: "deny", cmds: []string{"find . -fprint .git/hooks/pre-commit", "find . -fprintf .git/hooks/pre-commit '%p'",
			"find . -fls .git/hooks/pre-commit", "find . -name x -fprint0 .git/hooks/pre-push"}},
		{want: "allow", cmds: []string{"find .git/hooks -name x", "find . -fprint /tmp/list"}},
		// a link to .git names its hooks under another path
		{setup: gitLink, want: "deny", files: []string{"g/hooks/pre-commit"}},
		{setup: gitLink, want: "deny", cmds: []string{"echo x > g/hooks/pre-commit", "mv g/hooks /tmp/h"}},
		{want: "allow", cmds: []string{"git commit -m x", "git push -n", "git merge -n topic", "git push --dry-run"}},
		// a hooks dir not under .git, a .github near-miss, and reads of a real hook are fine
		{want: "allow", cmds: []string{"echo x > src/hooks/use.ts", "echo x > .github/hooks/run", "cat .git/hooks/pre-commit",
			"rg -n foo .git/hooks"}},
	},
	"block-eric-top": {
		{want: "deny", files: []string{".eric/x.txt", ".eric/tmp/x.txt", ".Eric/x.txt", ".ERIC/tmp/x"}},
		{want: "allow", files: []string{".eric/scratch/2026-01-01-x/x.txt", ".eric/notes/2026-01-01-x.md", ".eric/reminders.md", "x/.eric.txt",
			".Eric/Scratch/2026-01-01-x/x.txt"}},
		{env: map[string]string{"HOME": "{home}"}, want: "deny", cmds: []string{"echo x > .eric/x.txt", `zsh -c 'log foo' 2>"$HOME/.eric/err.txt"`,
			"touch ~/.eric/x", "mkdir -p .eric/tmp", "cp /tmp/x .eric/", "mv /tmp/x ~/.eric/y", "echo x | tee .eric/x", "cd .eric && echo x > y",
			"cp -t .eric/ /tmp/x", "ln -s /tmp/x .eric/foo", "install -d .eric/foo", "git worktree add .eric/wt", "rsync -a /tmp/x .eric/",
			"install -dm755 .eric/foo", "sed -n 'w .eric/stray' f", `python3 -c "open('.eric/x.txt', 'w')"`}},
		{env: map[string]string{"HOME": "{home}"}, want: "allow", cmds: []string{"echo x > .eric/scratch/2026-01-01-x/x.txt", "mkdir -p ~/.eric/scratch/2026-01-01-x",
			"cp /tmp/x .eric/notes/", "cat .eric/x.txt", "ls ~/.eric"}},
		{setup: func(f *fixture) { f.write("AGENTS.md", "keep the catalog in `.eric/catalog/`\n") }, want: "allow", cmds: []string{"echo x > .eric/catalog/a.txt"}},
		// the entry an AGENTS.md names is a whole name, not a prefix
		{setup: func(f *fixture) { f.write("AGENTS.md", "keep the catalog in `.eric/catalog/`\n") }, want: "deny", cmds: []string{"echo x > .eric/cat"}},
		// a .eric folder inside another one is checked too
		{want: "deny", files: []string{".eric/scratch/2026-01-01-x/wt/.eric/stray.txt"}},
	},
	// the case table sends no transcript, so the check stays quiet. TestDurableWriteNote covers the rest
	"note-durable-write": {
		{want: "allow", files: []string{".eric/notes/2026-01-01-x.md"}},
	},
	// the case table sends no transcript, so the check stays quiet. TestRepoInstructions covers the rest
	"load-repo-instructions": {
		{setup: func(f *fixture) { f.write("AGENTS.md", "rules\n") }, want: "allow", files: []string{"new.txt"}},
	},
	"block-write-tracked": {
		{want: "deny", files: []string{"tracked.txt"}},
		// Edit cannot change a binary file either, so Write over one is the only way
		{want: "allow", files: []string{"untracked.nix", "new.txt", "blob.png"}},
	},
	"git-add-before-nix": {
		{want: "warn", cmds: []string{"nix build", "nix flake check", "nix -L build", "nix --print-build-logs build", "nix fmt",
			"nix eval --raw --inputs-from . nixpkgs#hello.version", "nix build -o result nixpkgs#hello"}},
		// a system activation with untracked files asks, since a post-exec warning lands after the change
		{want: "ask", cmds: []string{"sudo darwin-rebuild switch --flake .", "nh darwin switch", "just switch"}},
		// nix shell/develop with no command reads stdin, so the parse-level check denies before git-add runs
		{want: "deny", reason: "reads its script from standard input", cmds: []string{"nix shell .#hello", "nix develop"}},
		{want: "allow", cmds: []string{"nix shell nixpkgs#jq --command jq .", "nix eval --raw nixpkgs#hello.version",
			"nix run github:o/r -- .", "nix build --no-link nixpkgs#hello nixpkgs/nixos-unstable#jq", "nix shell nixpkgs#jq -c jq ."}},
		{want: "allow", cmds: []string{"git status", "rg -n home-manager modules", "ls ~/.local/state/home-manager /tmp",
			// the dry run and the untracked check use the directory a later cd moves to
			"git status && cd jb && just build",
			`cd "$d" && nix build`}},
		{dir: "jb", want: "allow", cmds: []string{"just build"}},
		{dir: "jb", want: "warn", cmds: []string{"just switch", "just -f justfile switch"}},
		{dir: "sub", want: "ask", cmds: []string{"darwin-rebuild switch --flake ."}},
		{dir: "sub", setup: func(f *fixture) { f.git("sub", "add", "new.lua") }, want: "allow", cmds: []string{"nix build"}},
		// the repo checked is the flake the command names, and a remote flake has no local files
		{setup: func(f *fixture) { f.git("sub", "add", "new.lua") }, want: "allow", cmds: []string{"nix develop ./sub --command true",
			"nix build ./sub#x", "nix develop nixpkgs#go --command true", "darwin-rebuild switch --flake ./sub"}},
		{dir: "sub", setup: func(f *fixture) { f.git("sub", "add", "new.lua") }, want: "warn", cmds: []string{"nix build ../jb#x",
			"nix develop {repo} -c true"}},
		// a dev shell is built from .nix files and flake.lock, so no other untracked file matters to it
		{dir: "jb", want: "allow", cmds: []string{"nix develop --command latexmk x.tex", "nix shell .#x -c true"}},
		{dir: "jb", want: "warn", cmds: []string{"nix develop -c true; nix build", "nix develop -c nix build"}},
		{dir: "jb", setup: func(f *fixture) { f.write("jb/flake.lock", "{}\n") }, want: "warn", cmds: []string{"nix develop -c true"}},
		{dir: "sub", setup: func(f *fixture) { f.git("sub", "add", "new.lua") }, want: "ask", cmds: []string{"darwin-rebuild switch --flake ../jb#host"}},
	},
	"strip-claude-attribution": {
		{want: "allow", cmds: []string{"git commit -m 'x'"}},
		// trailer words outside a commit message, or mid-line in one, are text, not a trailer
		{want: "allow", cmds: []string{`git commit -m "guard: handle Claude-Session: trailers"`,
			"rg -n 'generated with claude' a.txt; git commit -m y",
			`git commit -m "strip-claude-attribution: also match 'Generated with Claude'"`}},
		{harness: "codex", want: "allow", cmds: []string{"git commit -m 'x\n\nCo-Authored-By: Claude <noreply@anthropic.com>'"}},
	},
	"block-global-search": {
		// a real home path, since the nix build sandbox sets HOME to /homeless-shelter
		{env: map[string]string{"HOME": "/home/user"}, want: "deny", cmds: []string{"find / -name nope", "rg x /nix", "rg x /nix/store/", "fd x /nix/store/*", "grep -r x /nix/var/nix",
			"rg x $HOME", "rg --files /", "sudo find / -name x", "cd -- $d && rg x .",
			"d=$(fd -t d gitsigns . | head -1); cd $d && rg -l GitSignsUpdate .", "cd ${d:-}\nrg x .",
			// a relative search after a cd into a filesystem-wide root scans that root
			"cd / && rg x .", "cd ~ && fd x", "cd /nix/store; find . -name x",
			"env -C / rg x .", "sudo -D / fd x", "cd /; true || cd /tmp; rg x .", "cd /; if false; then cd /tmp; else rg x .; fi",
			"cd /; cd /tmp; cd -; rg x .", "cd /tmp && cd -LP / && rg x .", "rg x /.", "rg x //", "find /. -name x", "rg x ~/.",
			"rg x /tmp/..", "find -O3 / -name x", "find -x / -name x", "find -HL / -name x", "find -D tree -f / -name x", "cd / && find -name x",
			"cd / && find -follow -name x", "cd / && find -fstype apfs -name x", "rg -- -foo /", "egrep -r x /", "rg -e foo /",
			// a glob or cdpath can land a cd somewhere the literal path does not name
			"cd /ni? && rg foo .", "cdpath=(/); cd nix && rg foo .",
			// an option's value is not the pattern, and a glob of a root scans that root
			"cd ~ && rg -t nix foo", "cd ~ && rg -g '*.nix' foo", "cd ~ && fd -e nix foo", "rg x /*", "fd x ~/*", "rg x $HOME/*",
			// env -C to a relative path still starts from wherever the unquoted cd went
			"cd $x && env -C . rg x", "cd $x && env -C sub rg x",
			// grep reads a long option's prefix and a cluster of letters, so either may be -r
			"cd / && grep --recur foo", "cd / && grep -rin foo", "cd / && grep --re foo", "cd / && grep --f pats -r",
			// --binary is grep's own flag and also starts --binary-files, so it must not take the root as its value
			"grep -r x --binary /",
			// --color and --colour take a value only in the same word, as --color=always
			"grep -r x --color /", "grep -r x --colour /",
			// these search the directory, or the root they name, even at the end of a pipe
			"cd / && ls | rg --files", "cd / && ls | fd foo", "ls | rg foo /", "for d in /tmp /; do rg x $d; done",
			// devices, the data volume, a whole mounted volume, and the app and package roots are filesystem-wide too
			"rg x /dev", "fd x /System/Volumes/Data", "rg x /Volumes/disk", "rg x /opt", "fd x /Applications/",
			"cd / && egrep -r foo", "cd / && fgrep -R foo"}},
		// .. from a repo in home climbs to home itself
		{env: map[string]string{"HOME": "{repo}/.."}, want: "deny", cmds: []string{"rg x ..", "fd x ..", "find .. -name x"}},
		{want: "allow", cmds: []string{`cd "${d:?}" && rg -l GitSignsUpdate .`, `cd "$d" && rg x .`, "cd $dir/sub && rg x .", "cd $d && ls",
			`echo "cd $d && rg x ."`, "cd ${d:?} && rg x .", "rg foo .", "fd x .", "find . -name x", "rg foo {repo}",
			"grep -n x /nix/store/abc-etc-zshenv", "rg / src", `echo "rg x /"`, "cat <<EOF\nrg x /\nEOF", "echo ${(f)x}",
			"d=/tmp; cd $d && rg x .", "cd $d && rg x /tmp", "cd / & rg x .", "grep --color foo file",
			// a variable root, as a loop over files gives, and a path below a system root
			`for f in a b; do rg x "$f"; done`, `rg x "$f"`, "rg x /Volumes/disk/proj", "rg x /dev/null", "fd x /opt/homebrew/bin",
			`rg -e "$(cat pat)" src`,
			// a root the guard cannot read is almost never / or ~
			"rg foo $(dirname a/b)", `find "$(pwd)/src" -name x`,
			// rg at the end of a pipe reads the pipe when it names no path, and grep, egrep, and fgrep do without -r
			"cd / && ls | rg foo", "cd / && ls | grep foo", "cd / && ls | egrep foo", "cd / && ls | fgrep foo",
			// env -C or sudo -D to an absolute path moves the search off wherever the unquoted cd went
			"cd $x && env -C /tmp rg foo", "cd $x && sudo -D /tmp rg foo", "cd $x && env -C /tmp bash -c 'rg foo'"}},
	},
	"block-symlink-clobber": {
		{want: "deny", cmds: []string{"echo x > managed-link", "mv /tmp/x managed-link && echo ok", "cp /tmp/x managed-link; ls",
			"cp /tmp/x managed-link 2>/dev/null", "printf x | tee managed-link >/dev/null", "cp a b; cp /tmp/x managed-link",
			"echo x &> managed-link", "echo x >| managed-link", "sed -i s/a/b/ managed-link", "truncate -s 0 managed-link",
			"{ echo x; } > managed-link", "sed -i s/a/b/ managed-link other", "truncate -s 0 managed-link other",
			"cp /tmp/x/managed-link .", "ln -sf /tmp/x managed-link", "install /tmp/x managed-link",
			`python3 -c "open('managed-link', 'w').write('x')"`, `awk '{ print > "managed-link" }' f`}},
		// a shell write through a linked folder that leads outside the managed roots, as a file tool write is denied
		{env: map[string]string{"HOME": "{home}"}, setup: awayLinks, want: "deny", cmds: []string{"echo x > linkdir/new.txt"}},
		{env: map[string]string{"HOME": "{home}"}, setup: awayLinks, want: "allow", cmds: []string{"echo x > home/cfglink/new.txt"}},
		// a relative path after a leading cd names a file in that directory
		{setup: func(f *fixture) { f.link("sub/link") }, want: "deny", cmds: []string{"cd sub && cp /tmp/x link"}},
		{want: "allow", cmds: []string{"cp /tmp/x other 2>/dev/null"}},
	},
	"ask-dangerous-git": {
		{want: "ask", cmds: []string{"git reset --hard", "direnv exec . git reset --hard", `bash -c "git reset --hard"`, "git clean -x -f",
			"git stash drop", "git stash clear", "git checkout -f main", "git switch --discard-changes main", "git worktree remove --force x",
			"git clean --force", "git clean -d --force", `bash -c "echo \"a b\" && git reset --hard"`, "git checkout -- f",
			"git checkout feature -- src", "git restore f", "git restore -W f", "git restore -S -W .", "git restore --source=HEAD f",
			"git switch -C main", "git checkout -B main", "git rebase main", "git reflog expire --all", "git filter-branch",
			"git branch -D x", "git branch -d -f x", "git rebase --skip", "git reset HEAD~1", "git reset --soft HEAD~1",
			"git reset --keep HEAD~1", "git reset --merge", "gh pr checkout -f 1", "gh pr checkout 1 --force",
			"gh -R o/r pr checkout --force 1", "gh --repo=o/r pr checkout -f 1",
			// git reads a unique prefix of a long option as the option
			"git reset --har", "git checkout --forc main", "git branch --delet --forc x", "git clean --forc",
			// checkout of an existing path discards its changes, with or without --
			"git checkout tracked.txt", "git checkout HEAD tracked.txt", "git replace HEAD main",
			"git checkout -qf main", "git branch -qD foo", "git switch -qC main",
			// clean deletes without -f when clean.requireForce is off, or in its interactive mode
			"git -c clean.requireForce=false clean -d", "git clean -i"}},
		{want: "allow", cmds: []string{"git checkout -b sub", "git reset tracked.txt", "git switch -c sub", "git -C sub switch main"}},
		{want: "allow", cmds: []string{"git stash list", "git clean -n", "git checkout main", "git switch -c feat", "git worktree remove x",
			"git restore --staged f", "git restore -S f", "git branch -d x", "git rebase --continue", "git rebase --abort",
			"git rebase --quit", "git reset", "git reset -q", "git reset -- f", "git reset HEAD -- f", "gh pr checkout 1"}},
	},
	"block-worktree": {
		{want: "deny", reason: "new-worktree.sh", cmds: []string{"git worktree add ../wt", "git worktree add -b x /tmp/wt", "git worktree add .claude/worktrees/a"}},
		{want: "allow", cmds: []string{"git worktree add .eric/worktrees/x", "git worktree add -b x .eric/worktrees/x HEAD", "git worktree list"}},
		{want: "deny", reason: "plain git worktree remove", cmds: []string{"git worktree remove --force .eric/worktrees/x", "git worktree remove -f -f x"}},
		{setup: func(f *fixture) { f.write("sub/.gitmodules", "") }, want: "allow", cmds: []string{"git worktree remove --force sub"}},
		{want: "allow", cmds: []string{"git worktree remove .eric/worktrees/x", "git worktree prune"}},
	},
	"block-agent-worktree": {
		{tool: "Agent", want: "deny", reason: "new-worktree.sh", inputs: []map[string]any{{"prompt": "x", "isolation": "worktree"}}},
		{tool: "Agent", want: "allow", inputs: []map[string]any{{"prompt": "x"}, {"prompt": "x", "isolation": "remote"}}},
	},
	"block-browser-url": {
		{tool: "mcp__claude-in-chrome__navigate", want: "deny", reason: "mail, calendar, or documents", inputs: []map[string]any{
			{"url": "https://mail.google.com/mail/u/0/"}, {"url": "calendar.google.com"}, {"url": "https://DRIVE.google.com/x"},
			{"url": "http://docs.google.com/document/d/1"}, {"url": "docs.google.com:443/x"},
			// a trailing dot names the same host, and gmail.com redirects to mail.google.com
			{"url": "https://mail.google.com./mail"}, {"url": "https://gmail.com"}, {"url": "www.gmail.com"}}},
		// a navigate inside a batch is checked too
		{tool: "mcp__claude-in-chrome__browser_batch", want: "deny", inputs: []map[string]any{{"actions": []any{
			map[string]any{"name": "computer", "input": map[string]any{"action": "screenshot"}},
			map[string]any{"name": "navigate", "input": map[string]any{"url": "https://docs.google.com/x"}}}}}},
		{tool: "mcp__claude-in-chrome__navigate", want: "allow", inputs: []map[string]any{
			{"url": "https://www.google.com/search?q=docs.google.com"}, {"url": "https://github.com"}, {"url": "back"},
			{"url": "https://maps.google.com"}, {"url": "https://example.com/mail.google.com"}}},
	},
	"block-commit-style": {
		{want: "allow", cmds: []string{"git commit -m 'fix sketchybar'"}},
		{want: "deny", reason: "sentences", cmds: []string{"git commit -m 'fix sketchybar\n\nIt broke on 27.2.'"}},
	},
	"block-scratchpad": {
		{want: "allow", cmds: []string{"echo x > .eric/scratch/2026-01-01-x/a.txt", "cat /private/tmp/claude-501/s/1/scratchpad/a.txt"}},
		{want: "deny", reason: "new-scratch.sh", cmds: []string{"echo x > /private/tmp/claude-501/s/1/scratchpad/a.txt",
			"mkdir -p /tmp/claude-501/s/1/scratchpad/y", "cd /private/tmp/claude-501/s/1/scratchpad && echo x > a.txt",
			"cp tracked.txt /private/tmp/claude-501/-Users-x/abc/scratchpad/"}},
		{want: "deny", reason: "new-scratch.sh", files: []string{"/private/tmp/claude-501/s/1/scratchpad/a.py"}, content: "x"},
	},
	// the case table sends no transcript, so no ask can be read. TestUnaskedArtifact covers the rest
	"block-unasked-artifact": {
		{tool: "mcp__claude-artifacts__publish_version", want: "deny", reason: "do not retry", inputs: []map[string]any{{"content": "x"}}},
	},
	"block-agent-commit": {
		{want: "deny", cmds: []string{"git status --short\ngit commit -m x", "direnv exec . git commit -m x", `bash -c "git commit -m x"`,
			"git -c 'alias.c=commit -m x' c", "git -calias.c=commit c", "bash -c 'echo \"a\nb\"\ngit commit -m x'", "git pull",
			"git pull --rebase", "git subtree add --prefix=x r main", "git -c include.path=/tmp/x c",
			"git --config-env=alias.c=X c", "git --config-env alias.c=X c",
			"GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=alias.c GIT_CONFIG_VALUE_0=commit git c", "env GIT_DIR=sub/.git git commit -m x",
			"export GIT_CONFIG_GLOBAL=/tmp/x",
			"git commit -m --abort", "git commit -m --dry-run", "git commit -- --dry-run", "git commit --author --dry-run -m x",
			"git rebase main", "git rebase --continue", "XDG_CONFIG_HOME=/tmp/x git status",
			// these move a branch too
			"git branch -f main feat", "git branch -M x", "git fetch . feat:main", "git fetch origin +main:refs/heads/main", "git fast-import",
			"git fetch . feat:heads/main", "git pull . feat:heads/main", "git worktree add -B main ../wt feat",
			"git symbolic-ref refs/heads/main refs/heads/feat", "git pull --ff-only . feat", "git pull --ff-only ../other main",
			"git pull --ff-only /tmp/other main", "git branch -D main && git branch main feat", "git branch -d x; git branch x feat",
			"git branch main feat"}},
		{want: "allow", cmds: []string{"git branch x", "git branch -d x", "git fetch origin", "git fetch origin main",
			"git pull --ff-only origin main", "git branch -d x; git branch y feat", "git worktree add ../wt feat", "git symbolic-ref HEAD",
			"git fetch origin +refs/heads/*:refs/remotes/origin/*", `echo "docs mention GIT_DIR=x"`,
			// git's global -C names the repo, not branch -C, which copies a branch
			"git -C sub branch -a", "git -C sub branch --show-current"}},
		// a setting git reads from the environment moves the repo or config the gate reads, wherever it is set
		{setup: config(".", "eric-agent.commit", "on"), want: "deny", reason: "Agents never set",
			cmds: []string{"GIT_COMMON_DIR=x git commit -m x", "GIT_INDEX_FILE=x git commit -m x", "export GIT_DIR=x"}},
		{setup: config(".", "eric-agent.commit", "on"), want: "allow", cmds: []string{`git commit -m "handle GIT_DIR= in the guard"`}},
		// branch mode allows only commands that move the checked-out branch
		{setup: func(f *fixture) {
			config(".", "eric-agent.commit", "branch")(f)
			f.git(".", "checkout", "-q", "-b", "feat")
		}, want: "deny", cmds: []string{"git update-ref refs/heads/main HEAD", "git branch -f main HEAD", "git fetch . feat:main"}},
		// wrappers that run git as a later word, and shells that read their script from a here-string or heredoc
		{want: "deny", cmds: []string{"caffeinate git commit -m x", "noglob git commit -m x", "stdbuf -o0 git commit -m x",
			"flock /tmp/l git commit -m x", "flock /tmp/l -c 'git commit -m x'", "env --frob x git commit -m x", "xcrun git commit -m x", "env -S 'git commit -m x'",
			"bash <<<'git commit -m x'", "bash <<'EOF'\ngit commit -m x\nEOF", "nix run nixpkgs#git -- commit -m x",
			"nix-shell -p git --run 'git commit -m x'", "git update-ref refs/heads/main HEAD",
			// an option value is not -n, and --continue commits
			"git cherry-pick -X n abc", "git cherry-pick --strategy-option n abc", "git cherry-pick --continue",
			// -m's value is not --abort, and a back-out flag beside other words is not a plain back-out
			"git merge -m --abort feature", "git merge --into-nam --abort", "git merge --abort feature"}},
		// a shell reading its script from a pipe hides it from every guard
		{want: "deny", reason: "standard input", cmds: []string{"echo 'git status' | bash"}},
		// a nested parse error names the script
		{want: "deny", reason: `nested script: echo "x`, cmds: []string{`echo hi; bash -c 'echo "x'`}},
		{want: "allow", cmds: []string{
			// a -c script with a newline inside quotes parses whole, so a later line is still checked
			"bash -c 'echo \"a\nb\"\ngit status'",
			"bash ./run.sh", "caffeinate -i sleep 1", "flock /tmp/l true", "command -v bash", "command -V zsh", "bash --version | head -1",
			"/bin/bash --help", "git merge --abort", "git cherry-pick --quit", "git pull --ff-only", "git config --get alias.lg",
			"git commit --dry-run --short -- a b", "git commit -m x --dry-run", "git rebase --abort", "git rebase --edit-todo",
			// -n applies the change without committing it
			"git cherry-pick -n abc", "git cherry-pick --no-commit abc", "git cherry-pick -nx abc", "git revert -n abc",
			"git cherry-pick -m 1 -n abc",
			// commit-tree only writes an object, so a trial merge needs no setting
			"git commit-tree HEAD^{tree} -m x", "git merge-tree --write-tree main feat",
			"git config --get eric-agent.commit", "git -C . config --show-origin --get-all eric-agent.commit",
			"git config --show-scope --list", "git config -l", "git config get --all eric-agent.commit", "git config list --show-origin",
			// -h and the completion helper print and exit
			"git commit -h", "git merge --git-completion-helper-all", "git commit --help", "git -C . push -h"}},
		{setup: config(".", "eric-agent.commit", "on"), want: "allow", cmds: []string{"git commit -m x", "git pull",
			"git commit-tree HEAD^{tree} -m x", "git subtree add --prefix=x r main", "git commit -C HEAD", "direnv exec . git commit -C HEAD",
			"env FOO=1 git commit -m x", "git -C {repo} commit -m x; cd sub", "T={repo}; git -C $T commit -m x"}},
		// a repo named by a shell expansion cannot be resolved, so the denial says that, not that commits are off
		{setup: config(".", "eric-agent.commit", "on"), want: "deny", reason: "shell variable",
			cmds: []string{"cd $T && git commit -m x", `git -C "$(pwd)" commit -m x`, "T=$(pwd); git -C $T commit -m x"}},
		// every repo a command commits in must allow it, in either order. sub is off, so a cd or -C there denies,
		// and --git-dir, --work-tree, core.worktree, and find -execdir deny since the guard does not follow them
		{setup: config(".", "eric-agent.commit", "on"), want: "deny", cmds: []string{"git commit -m x; git -C sub commit -m x",
			"git -C sub commit -m x; git commit -m x", "git status && cd sub && git commit -m x", "git --git-dir=sub/.git commit -m x",
			"git --work-tree=sub commit -m x", "pushd sub && git commit -m x", "cd -P sub && git commit -m x",
			"git -C . -C sub commit -m x", "git -c core.worktree=sub commit -m x", "env -C sub git commit -m x",
			"env --chdir=sub git commit -m x", "sudo -D sub git commit -m x", `find sub/flake.nix -execdir git commit -m x \;`,
			"(cd sub) && git -C sub commit -m x",
			// a cd in a branch that may not run, or a function called after a cd, still reaches the commit gate
			"false && cd sub; git commit -m x", "f() { git commit -m x; }; cd sub; f"}},
		// the guard follows each cd, pushd, -C, env -C, sudo -D, and literal variable to the repo a commit lands in
		{setup: func(f *fixture) {
			config(".", "eric-agent.commit", "on")(f)
			config("sub", "eric-agent.commit", "on")(f)
		}, want: "allow", cmds: []string{"git status && cd sub && git commit -m x", "pushd sub && git commit -m x",
			"R=sub; git -C $R commit -m x", "env -C sub git commit -m x", "sudo -D sub git commit -m x",
			"(cd sub && git commit -m x) && git commit -m y", "git -C . -C sub commit -m x", "pushd sub && popd && git commit -m x",
			"cd sub; cd ..; git commit -m x"}},
		{setup: func(f *fixture) {
			config(".", "eric-agent.commit", "branch")(f)
			f.git(".", "checkout", "-q", "-b", "feat")
		}, want: "allow", cmds: []string{"git commit -m x", "git pull"}},
		{setup: config(".", "eric-agent.commit", "branch"), want: "deny", cmds: []string{"git commit -m x", "git pull",
			"git subtree add --prefix=x r main"}},
		// a repo the command makes in an agent's scratch folder is the agent's own
		{want: "allow", cmds: []string{
			`S={repo}/.eric/scratch/2026-01-01-x/demo; mkdir -p "$S" && cd "$S" && git init && git commit -m x`,
			`S=.eric/scratch/2026-01-01-x; git init -q -b main $S/d && git -C $S/d commit -qm x`,
			`S=$PWD/.eric/scratch/2026-01-01-x/c; git clone -q . "$S" && cd -- "${S:?}" && git checkout -b y && git commit -m x`,
			"cd .eric/scratch/2026-01-01-x && git init r && cd r && git add -A && git commit -m x",
			"(git init .eric/scratch/2026-01-01-x/r && cd .eric/scratch/2026-01-01-x/r && git commit -m x)",
			// git -C on a folder that is not there runs nothing
			"S=.eric/scratch/2026-01-01-x/r; git init $S; git -C $S add -A; git -C $S commit -m x",
			"cd sub; S={repo}/.eric/scratch/2026-01-01-x/r\ngit clone -q . $S\ngit -C $S commit -m x"}},
		{setup: scratchScript, env: map[string]string{"HOME": "{home}"}, want: "allow", cmds: []string{
			`d=$(~/.agents/bin/new-scratch.sh t) && git init "$d/r" && git -C "$d/r" commit -m x`,
			`d=$(~/.agents/bin/new-scratch.sh t); git init -q "$d/r" && cd "$d/r" && git commit -m x`}},
		// a clone, init, or cd that may have failed leaves the commit in the repo around it
		{want: "deny", reason: "does not exist", cmds: []string{
			"S=.eric/scratch/2026-01-01-x/b\ngit clone https://x.test/a/b $S\ncd $S\ngit add -A\ngit commit -m x",
			"S={repo}/.eric/scratch/2026-01-01-x/b; git init $S; cd $S; git commit -m x",
			"S={repo}/.eric/scratch/2026-01-01-x/b; git init $S; cd $S && git commit -m x",
			"S={repo}/.eric/scratch/2026-01-01-x/b; cd $S; git init && git commit -m x",
			"S={repo}/.eric/scratch/2026-01-01-x/b; git clone u $S | tail -1 && cd $S && git commit -m x",
			"S={repo}/.eric/scratch/2026-01-01-x/b; mkdir -p $S && cd $S && { git init; git commit -m x; }",
			"S={repo}/.eric/scratch/2026-01-01-x/b; git init $S || true && cd $S && git commit -m x",
			"S={repo}/.eric/scratch/2026-01-01-x/b; ! git init $S && cd $S && git commit -m x",
			"S=.eric/scratch/2026-01-01-x; cd $S; git init r; git -C r commit -m x",
			// mkdir makes the folder even when the clone fails
			"S=.eric/scratch/2026-01-01-x/b; mkdir -p $S; git clone u $S; git -C $S commit -m x"}},
		{setup: scratchScript, env: map[string]string{"HOME": "{home}"}, want: "deny", cmds: []string{
			`d=$(~/.agents/bin/new-scratch.sh t); git clone u "$d"; git -C "$d" commit -m x`,
			`d=$(~/.agents/bin/new-scratch.sh t); git init "$d/r"; cd "$d/r"; git commit -m x`}},
		// with no git init, a new folder there is part of the repo around it or a worktree of another
		{want: "deny", reason: "does not exist", cmds: []string{
			"S=.eric/scratch/2026-01-01-x/demo; mkdir -p $S && cd $S && git commit -m x",
			"S=.eric/scratch/2026-01-01-x/wt; git worktree add -b y $S && cd $S && git commit -m x",
			"git init new && cd new && git commit -m x", "S=.eric/scratch/notes/demo; git init $S && git -C $S commit -m x",
			"git init .eric/scratch/2026-01-01-x/a && git -C .eric/scratch/2026-01-01-x/b commit -m x"}},
		// one that exists follows its repo's setting
		{setup: func(f *fixture) {
			f.write(".eric/scratch/2026-01-01-x/demo/f", "x\n")
			f.git(".", "worktree", "add", "-q", "-b", "feat", ".eric/scratch/2026-01-01-x/wt")
		}, want: "deny", reason: "are off", cmds: []string{
			"cd .eric/scratch/2026-01-01-x/demo && git init && git commit -m x",
			"cd .eric/scratch/2026-01-01-x/wt && git init && git commit -m x",
			"S=.eric/scratch/2026-01-01-x/new; git init $S && git -C $S commit -m x; git commit -m x"}},
		// an agent- branch is the agent's own, so a command that moves only it needs no setting,
		// but one that can move another branch still does
		{setup: func(f *fixture) { f.git(".", "checkout", "-q", "-b", "agent-x") }, want: "allow", cmds: []string{
			"git commit -m x", "git commit --amend -m x", "git merge feat", "git cherry-pick abc", "git revert abc", "git pull",
			"git rebase main", "git rebase -i main", "git rebase --onto main a", "git rebase -X theirs main"}},
		{setup: func(f *fixture) { f.git(".", "checkout", "-q", "-b", "agent-x") }, want: "deny", cmds: []string{
			"git update-ref refs/heads/main HEAD", "git rebase main feat", "git rebase --onto main a feat",
			"git subtree add --prefix=x r main", "git commit -m x; git -C sub commit -m x", "git pull . feat:main"}},
		// the gates read HEAD before the command runs, so a switch earlier in it could commit on another branch
		{setup: func(f *fixture) { f.git(".", "checkout", "-q", "-b", "agent-x") }, want: "deny", reason: "own step", cmds: []string{
			"git switch main && git commit --allow-empty -m x", "git switch main && git merge feat", "git switch main && git cherry-pick abc",
			"git checkout main && git commit -m x", "git checkout main; git revert abc", "git -C . switch main; git commit -m x",
			"git symbolic-ref HEAD refs/heads/main && git commit -m x", "git stash branch main && git commit -m x",
			"git bisect start main && git commit -m x", `cd "$d" && git switch main; cd {repo} && git commit -m x`}},
		{setup: func(f *fixture) { f.git(".", "checkout", "-q", "-b", "agent-x") }, want: "allow", cmds: []string{
			"git checkout -- tracked.txt && git commit -m x", "git checkout HEAD tracked.txt && git commit -m x",
			"git symbolic-ref --short HEAD && git commit -m x", "git -C sub switch main; git commit -m x", "git commit -m x && git switch main"}},
		{setup: func(f *fixture) {
			config(".", "eric-agent.commit", "branch")(f)
			f.git(".", "checkout", "-q", "-b", "feat")
		}, want: "deny", reason: "own step", cmds: []string{"git switch main && git commit -m x", "git checkout main && git merge feat"}},
		// the prefix must start the branch name
		{setup: func(f *fixture) { f.git(".", "checkout", "-q", "-b", "my-agent-x") }, want: "deny", cmds: []string{"git commit -m x"}},
		// mid-rebase HEAD is detached, so the branch being rebased names whose branch it is
		{setup: midRebase("agent-x"), want: "allow", cmds: []string{"git rebase --continue", "git commit -m x"}},
		{setup: midRebase("feat"), want: "deny", cmds: []string{"git rebase --continue"}},
		{setup: config(".", "eric-agent.commit", "ask"), want: "ask", cmds: []string{"git commit -m x"}},
		{setup: func(f *fixture) {
			config(".", "eric-agent.commit", "ask")(f)
			config("sub", "eric-agent.commit", "on")(f)
		}, want: "ask", cmds: []string{"git -C sub commit -m x; git commit -m x"}},
		{setup: config(".", "eric-agent.commit", "ask"), harness: "codex", want: "deny", cmds: []string{"git commit -m x"}},
		// a configured alias is expanded, and one that runs a shell command is checked as that command
		{setup: config(".", "alias.ci", "commit", "alias.sh", "!git commit"), want: "deny", cmds: []string{"git ci -m x", "git sh"}},
		{setup: config(".", "alias.lines", "!wc -l"), want: "allow", cmds: []string{"git lines f"}},
	},
	"block-agent-push": {
		{setup: config(".", "eric-agent.push", "ask"), want: "ask", cmds: []string{"git push"}},
		{setup: config(".", "eric-agent.push", "ask"), harness: "codex", want: "deny", cmds: []string{"git push"}},
		{want: "deny", cmds: []string{"git push", "caffeinate git push", "noglob git push", "nix run nixpkgs#git -- push",
			"bash <<<'git push'", "git send-pack origin main", "git subtree push --prefix=x origin main", "git lfs push origin main",
			"GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=alias.p GIT_CONFIG_VALUE_0=push git p", "git --config-env=alias.p=X p",
			"git push -o --dry-run origin main", "git push origin -- -n",
			"direnv exec . git push", "nix develop -c git push", "xargs git push", `find . -exec git push \;`, "timeout 10 git push",
			`bash -c "git push origin main"`, "bash -l -c 'git push'",
			"bash -ec 'git push'", "sh -xc 'git push'", `bash -c "echo \"a\"; git push"`, "env -i git push", "command -p git push",
			"sudo git push", "nice git push", "nohup git push", "time git push", "eval git push", "git -P push",
			"git -c 'alias.p=!git push' p", "git -c alias.p=push p", "git --attr-source HEAD push"}},
		{want: "allow", cmds: []string{"git push --dry-run", "git push -n origin main", "direnv exec . git status",
			"nix develop -c git status", `bash -c "echo hi"`, "bash -c 'echo hi'", `echo "git push"`, `rg -n "bash -c 'git push'" docs`,
			`echo "a; git push"`, "cat <<EOF\ngit push\nEOF"}},
		// -C names the repo whose eric-agent.push applies, and every repo a command pushes from must allow it
		{setup: config("sub", "eric-agent.push", "on"), want: "allow", cmds: []string{"git -C sub push"}},
		{setup: config("sub", "eric-agent.push", "on"), want: "deny", cmds: []string{"git -C sub push; git push"}},
		{setup: config(".", "eric-agent.push", "on"), want: "allow", cmds: []string{"git push", "git send-pack origin main",
			"git subtree push --prefix=x origin main", "git lfs push origin main", "git push origin main -o agent-note"}},
		// branch mode allows a push only when every ref it updates is a branch other than main or master
		{setup: pushBranchMode("feat"), want: "allow", cmds: []string{"git push", "git push -u origin", "git push origin feat",
			"git push -u origin feat", "git push origin HEAD", "git push origin @", "git push origin +feat", "git push origin feat:feat",
			"git push origin HEAD:feat2", "git push origin feat feat2", "git push origin refs/heads/feat:refs/heads/feat",
			"git push origin feat:heads/feat2", "git push --repo=origin feat", "git push --force-with-lease origin feat",
			"git push origin main:feat2", "git push -q -u origin ext/x", "git push origin feat:refs/heads/v1", "git push origin feat:heads/v1"}},
		{setup: pushBranchMode("feat"), want: "deny", reason: pushMainMsg, cmds: []string{"git push origin main",
			"git push origin HEAD:main", "git push origin feat:master", "git push origin feat:refs/heads/main",
			"git push origin feat:heads/main", "git push origin feat main"}},
		// a push whose refs the guard cannot list, or that updates a tag or deletes a branch, is denied in branch mode
		{setup: pushBranchMode("feat"), want: "deny", reason: pushRefsUnknownMsg, cmds: []string{"git push --all origin",
			"git push --branches origin", "git push --mirror origin", "git push --tags origin", "git push --follow-tags origin feat",
			"git push origin v1", "git push origin feat:refs/tags/v2", "git push origin feat:tags/v2", "git push origin :feat",
			"git push -d origin feat", "git push --delete origin feat", "git push --prune origin 'refs/heads/*:refs/heads/*'",
			"git push origin 'refs/heads/*'", "git push origin nosuch", "git push origin HEAD~1:feat", "git push origin feat:",
			"git send-pack origin feat", "git subtree push --prefix=x origin feat", "git lfs push origin feat",
			"git push --frob origin feat",
			// git sends an unqualified destination to the remote ref of that name, which a local tag stands for
			"git push origin feat:v1", "git push origin +feat:v1", "git push origin HEAD:v1"}},
		// a push with no refspec pushes the checked-out branch only under push.default simple or current,
		// with no remote.<name>.push refspecs configured
		{setup: pushBranchMode(""), want: "deny", reason: pushMainMsg, cmds: []string{"git push", "git push origin",
			"git push origin HEAD"}},
		{setup: pushBranchMode(""), want: "allow", cmds: []string{"git push origin feat"}},
		// the gate reads HEAD before the command runs, so a switch earlier in it changes what HEAD pushes
		{setup: pushBranchMode("feat"), want: "deny", reason: "own step", cmds: []string{"git checkout main && git push origin HEAD",
			"git switch main && git push", "git switch -c agent-y && git push"}},
		{setup: func(f *fixture) {
			pushBranchMode("feat")(f)
			f.git(".", "checkout", "-q", "--detach")
		}, want: "deny", reason: pushRefsUnknownMsg, cmds: []string{"git push", "git push origin HEAD:feat"}},
		{setup: func(f *fixture) {
			pushBranchMode("feat")(f)
			config(".", "push.default", "matching")(f)
		}, want: "deny", reason: pushRefsUnknownMsg, cmds: []string{"git push", "git push origin"}},
		{setup: func(f *fixture) {
			pushBranchMode("feat")(f)
			config(".", "remote.origin.push", "refs/heads/main:refs/heads/main")(f)
		}, want: "deny", reason: pushRefsUnknownMsg, cmds: []string{"git push", "git push origin"}},
		{setup: func(f *fixture) {
			pushBranchMode("feat")(f)
			config(".", "push.default", "current")(f)
		}, want: "allow", cmds: []string{"git push", "git push origin"}},
		// a setting for this push can reroute where a refspec goes, so the refspec text no longer says
		{setup: pushBranchMode("feat"), want: "deny", reason: pushRefsUnknownMsg, cmds: []string{"git -c push.default=matching push",
			"git -c remote.origin.push=refs/heads/main:refs/heads/main push origin feat", "git --config-env=remote.origin.mirror=X push origin feat",
			"git -c branch.feat.merge=refs/heads/main -c push.default=upstream push origin feat"}},
		// a refspec with no colon follows remote.<name>.push, or branch.<name>.merge under push.default upstream,
		// and a mirror remote or push.followTags sends refs the refspecs do not name
		{setup: func(f *fixture) {
			pushBranchMode("feat")(f)
			config(".", "remote.origin.push", "refs/heads/feat:refs/heads/main")(f)
		}, want: "deny", reason: pushRefsUnknownMsg, cmds: []string{"git push origin feat"}},
		{setup: func(f *fixture) {
			pushBranchMode("feat")(f)
			config(".", "push.default", "upstream", "branch.feat.merge", "refs/heads/main")(f)
		}, want: "deny", reason: pushRefsUnknownMsg, cmds: []string{"git push origin feat"}},
		{setup: func(f *fixture) {
			pushBranchMode("feat")(f)
			config(".", "push.default", "upstream", "branch.feat.merge", "refs/heads/feat")(f)
		}, want: "allow", cmds: []string{"git push origin feat"}},
		{setup: func(f *fixture) {
			pushBranchMode("feat")(f)
			config(".", "remote.origin.mirror", "true")(f)
		}, want: "deny", reason: pushRefsUnknownMsg, cmds: []string{"git push origin feat", "git push origin feat:feat"}},
		{setup: func(f *fixture) {
			pushBranchMode("feat")(f)
			config(".", "push.followTags", "true")(f)
		}, want: "deny", reason: pushRefsUnknownMsg, cmds: []string{"git push origin feat"}},
		// agent- branches never leave the machine, even where pushes are on
		{setup: config(".", "eric-agent.push", "on"), want: "deny", reason: "throwaway",
			cmds: []string{"git push origin agent-x", "git push origin HEAD:agent-x", "git push -u origin agent-x:main",
				"git push --repo=origin agent-x", "git push origin +agent-x",
				"git push origin HEAD:refs/heads/agent-x", "git push origin refs/heads/agent-x:x"}},
		// the prefix must start the branch name
		{setup: config(".", "eric-agent.push", "on"), want: "allow", cmds: []string{"git push origin fix-agent-mode",
			"git push origin HEAD:feat/agent-mode"}},
		// an alias chain longer than the guard follows is unreadable
		{setup: config(".", "alias.a1", "a2", "alias.a2", "a3", "alias.a3", "a4", "alias.a4", "a5", "alias.a5", "a6", "alias.a6", "push"),
			want: "deny", cmds: []string{"git a1"}},
		{setup: func(f *fixture) {
			config(".", "eric-agent.push", "on")(f)
			f.git(".", "checkout", "-q", "-b", "agent-x")
		}, want: "deny", reason: "throwaway", cmds: []string{"git push", "git push origin main"}},
		{setup: func(f *fixture) {
			config(".", "eric-agent.push", "on")(f)
			midRebase("agent-x")(f)
		}, want: "deny", reason: "throwaway", cmds: []string{"git push"}},
	},
	"block-gh-write": {
		{want: "deny", cmds: []string{"direnv exec . gh pr create", `bash -c "gh pr create"`}},
		{want: "allow", cmds: []string{"gh pr view 1", "gh pr list", "gh pr diff 1", "gh run view 1", "gh run watch 1",
			"gh api repos/o/r/pulls", "gh search code x", "gh api -X GET search/code -f q='repo:o/r x' --jq '.items[].path'",
			"gh api --method=get search/code -F q=x", "gh api -XGET search/code -fq=x",
			`gh api graphql -f query='{search(query:"repo:o/r x", type:DISCUSSION, first:10){nodes{... on Discussion{number}}}}' --jq '.data'`,
			"gh api graphql -f query='query { viewer { login } }'", "gh --version", "gh version", "gh help pr", "gh pr comment --help",
			"gh repo read-file f", "gh repo autolink list", "gh repo deploy-key list", "gh repo license view mit", "gh ruleset check",
			"gh variable get X", "gh project item-list 1", "gh attestation verify f", "gh licenses", "gh run download 1", "gh pr checkout 1"}},
		{want: "deny", cmds: []string{"gh pr merge 1", "gh api -X DELETE repos/o/r", "gh api repos/o/r/issues -f title=x",
			"gh auth status --show-token", "gh api repos/o/r/issues -ftitle=x", "gh api repos/o/r/issues -Ftitle=x", "gh api -XPOST repos/o/r",
			"gh api --method=PATCH repos/o/r", "gh api -X GET -X POST repos/o/r -f x=1", "gh api --method PUT repos/o/r",
			"gh api -X post repos/o/r", "gh api graphql -f query='mutation { x }'", "gh api graphql -f query='{ a } mutation { x }'",
			"gh api graphql -F query=@q.graphql", "gh api graphql -f query='{ a }' --input q.json", `gh api graphql -f query="$Q"`,
			`gh api graphql -f query="{ $(cat q) }"`, "gh api graphql -f query='query($o: String!) { a(o: $o) }' -f o=x",
			"gh api graphql -f query='{ a }' -f query='mutation { x }'", "gh api repos/o/r/issues -f query='{ a }' -f title=x",
			"gh api -X POST graphql -f query='{ a }'", "gh pr comment 1 --body --help --edit-last", "gh repo deploy-key add k",
			"gh repo autolink create x y", "gh variable set X", "gh project item-add 1", "gh auth token",
			"gh auth status -t", "gh auth status -at", "gh -R o/r auth status --show-token=false"}},
		// leading global flags (-R/--repo, --hostname) before the subcommand must not shift where it is read
		{want: "allow", cmds: []string{"gh -R owner/repo run list", "gh --repo owner/repo pr view 5", "gh -R o/r run watch 123",
			"gh --hostname github.com run list", `gh -R "$(git remote get-url origin)" run list -L1`, "gh -R o/r --version"}},
		// a write still denies behind a leading flag
		{want: "deny", cmds: []string{"gh -R o/r pr create", "gh --repo o/r pr merge 5", "gh -R o/r api -X POST repos/o/r/issues",
			"gh -R o/r api repos/o/r/issues -f title=x",
			// gh reads an unknown flag before the subcommand as taking the next word, so api is --body's value here
			"gh --body api pr merge 5", "gh --x api repos/o/r"}},
		// every read internal/ghpolicy/gh.go lists runs, aliases and conditional reads too
		{want: "allow", cmds: []string{"gh pr ls", "gh cs ls", "gh rs ls", "gh ext ls", "gh browse", "gh browse 12", "gh browse -n",
			"gh completion -s zsh", "gh codespace logs", "gh issue artifact list 1", "gh event subscription view 1",
			"gh repo set-default --view", "gh issue develop 1 --list", "gh event listen --subscription abc", "gh notify -s",
			"gh actions-lock --no-fix", "gh skyline --art-only", "gh markdown-preview", "gh skills show o/r",
			"gh pr view 1 --comments", "gh run view 1 --log-failed", "gh pr checks 1 --watch"}},
		// help counts only as a parsed help option, so a --help that is a flag's value does not pass a write
		{want: "deny", cmds: []string{"gh pr comment 1 --body --help", "gh event listen --resource https://github.com/o/r/pull/1",
			"gh issue develop 1", "gh repo set-default o/r", "gh notify", "gh notify -s -r", "gh actions-lock",
			"gh codespace ports forward 80:80", "gh dash", "gh co 1", "gh pr --repo o/r merge 5", "gh pr frob"}},
	},
	"block-shell-edit": {
		// a shell alias runs at the top of the repo, wherever git starts
		{setup: config(".", "alias.w", "!echo x > tracked.txt"), dir: "bin", want: "deny", cmds: []string{"git w"}},
		// git ignores an alias that shadows one of its commands, so git status runs status
		{setup: config(".", "alias.status", "!echo x > tracked.txt"), want: "allow", cmds: []string{"git status"}},
		{want: "deny", cmds: []string{"sed -i s/tracked/changed/ tracked.txt", "echo x > tracked.txt", "printf x | tee -a tracked.txt",
			`python3 -c "open('tracked.txt', 'w').write('x')"`, "perl -pi -e s/a/b/ tracked.txt", "printf x | tee new.txt tracked.txt",
			"cd sub && sed -i s/a/b/ flake.nix", `echo x > "$PWD/tracked.txt"`, "echo x > ${PWD}/tracked.txt", "cp /tmp/x tracked.txt",
			"mv /tmp/x tracked.txt", "cp -f /tmp/x /tmp/y tracked.txt", "git status && cd sub && echo x > flake.nix",
			"(cd sub) && echo x > tracked.txt", "F=tracked.txt; echo x > $F",
			// a device is skipped only once the path is cleaned, so /dev/.. climbs back out
			"echo x > /dev/../{real}/tracked.txt",
			// chdir is zsh's other name for cd
			"chdir sub && echo x > flake.nix",
			// noglob and nocorrect run a function in this shell too, where the call leaves it
			"f() { echo x > flake.nix; }; cd sub; noglob f", "f() { echo x > flake.nix; }; cd sub; nocorrect f",
			// a cd that find, env, or sudo runs is a child process, so the shell stays where it was
			`find . -maxdepth 0 -exec cd sub \; ; echo x > tracked.txt`, "env cd sub; echo x > tracked.txt",
			"sudo cd sub; echo x > tracked.txt", "nohup cd sub; echo x > tracked.txt",
			// builtin and command run cd in the shell itself
			"builtin cd sub && echo x > flake.nix", "command cd sub && echo x > flake.nix",
			// a runner that starts the interpreter still counts as a script
			`uv run python -c "open('tracked.txt', 'w').write('x')"`,
			"{ echo x; } > tracked.txt", `perl -e 'open(F, ">tracked.txt")'`, `ruby -e "File.write('tracked.txt', 'x')"`,
			`node -e "require('fs').appendFileSync('tracked.txt', 'x')"`, `python3 -c "open(\"tracked.txt\", \"w\")"`,
			`d=sub; cd -- "${d:?}" && echo x > flake.nix`, `python3 -c "p='tracked.txt'; open(o, 'w').write(open(p).read())"`,
			// a scratch directory resolves to a concrete path, so a .. escape out of it onto a tracked file is still caught
			`D=$(~/.agents/bin/new-scratch.sh x); echo y > "$D/../../../tracked.txt"`,
			// the cd-failed world of a conditionally-set var expands empty: "../${p}tracked.txt" becomes ../tracked.txt
			`cd sub && p=safe; echo x > "../${p}tracked.txt"`,
			// two such vars are checked in every mix: a set and b empty is tracked.txt
			`true && a=tracked; true && b=.bak; echo x > "$a.txt$b"`}},
		{env: map[string]string{"HOME": "{repo}"}, want: "deny", cmds: []string{`echo x > "$HOME/tracked.txt"`, "echo x > ${HOME}/tracked.txt"}},
		// a copy into a folder writes the source's name there, and these tools overwrite their destination too
		{want: "deny", cmds: []string{"cp /tmp/x/tracked.txt .", "cp /tmp/x/tracked.txt ./", "cp -t . /tmp/x/tracked.txt",
			"mv /tmp/x/flake.nix sub", "truncate -s 0 tracked.txt", "install /tmp/x tracked.txt", "dd if=/tmp/x of=tracked.txt",
			"rsync /tmp/x tracked.txt", "ln -sf /tmp/x tracked.txt", "sed -i s/a/b/ new.txt tracked.txt",
			"echo x >>| tracked.txt", "echo x &>| tracked.txt", "uv run sed -i s/a/b/ tracked.txt", `awk '{ print > "tracked.txt" }' f`,
			"sed -n 'w tracked.txt' f", "sort -o tracked.txt f", "git diff --output=tracked.txt"}},
		// a glob copy into a folder writes each match's name there
		{setup: func(f *fixture) { f.write("rep/tracked.txt", "x\n") }, want: "deny", cmds: []string{"cp rep/* .", "cp rep/t*.txt ./"}},
		{want: "allow", cmds: []string{"mv -t sub tracked.txt", "truncate -s 0 new.txt", "dd if=tracked.txt of=/tmp/x", "mkdir -p sub/x",
			"touch tracked.txt", "cp -r /tmp/x/dir ."}},
		{want: "allow", cmds: []string{"sed -n p tracked.txt", "sed -i s/a/b/ untracked.nix", "echo x > new.txt",
			"cat tracked.txt > /dev/null", "cp tracked.txt /tmp/x", "mv tracked.txt", "cp /tmp/x.png blob.png", "mv new.png blob.png",
			`echo "python: open('tracked.txt', 'w')"`, `python3 -c "p='blob.png'; open(o, 'w').write(open(p, 'rb').read())"`,
			// a write pattern in another call's words is a search, not a script
			`node --version && rg -n "writeFileSync" tracked.txt`, "python3 scripts/check.py && rg -n 'write_text' 'tracked.txt'"}},
		{want: "deny", reason: "tracked.txt", cmds: []string{"for f in new.txt tracked.txt; do echo x > $f; done",
			"for f in new tracked; do sed -i s/a/b/ $f.txt; done", "for d in sub .; do (cd $d && echo x > tracked.txt); done"}},
		// an existing note is untracked but held to the same rule, where a new one, scratch, and an image are not
		{setup: notes, want: "deny", reason: "is a note", cmds: []string{"sed -i s/a/b/ .eric/notes/a.md",
			"cd .eric/notes; f=a.md; sed -i -e '3,6d' $f", "echo x >> .eric/notes/a.md",
			`python3 -c "p='.eric/notes/a.md'; open(p, 'w').write('x')"`}},
		{setup: notes, want: "allow", cmds: []string{"cat .eric/notes/a.md", "echo x > .eric/notes/new.md",
			"sed -i s/a/b/ .eric/scratch/a.md", "cp /tmp/x.png .eric/notes/a.png", "cp .eric/notes/a.md .eric/scratch/a.md"}},
		// a script that only reads a tracked file may write elsewhere
		{want: "allow", cmds: []string{
			`python3 -c "t=open('tracked.txt').read(); open(o+'/new.txt', 'w').write(t)"`,
			"python3 - <<'E'\nimport os\nt = open(os.path.expanduser(\"{repo}/tracked.txt\"), 'r').read()\nopen(o, \"w\").write(t)\nE",
			`python3 -c "t=Path('tracked.txt').read_text(); Path(o).write_text(t)"`,
			"python3 - new.txt <<'E'\nimport sys\nd = {\"tracked.txt\": 1}\nwith open(sys.argv[1], \"w\") as f: f.write(str(d))\nE",
			`python3 -c "import sys; d='tracked.txt'; open(sys.argv[1], 'w')" new.txt`,
			`python3 -c "import sys; open(sys.argv[1]+'.bak','w').write(open(sys.argv[1]).read())" tracked.txt`,
			`python3 -c "import sys; s=open(sys.argv[1], encoding='utf-8').read(); open(o, 'w').write(s)" tracked.txt`,
			`python3 -c "s=open('tracked.txt', encoding='utf-8').read(); open(o, 'w').write(s)"`,
			`python3 -c "s=open('tracked.txt', mode='r', errors='replace').read(); open(o, 'w').write(s)"`,
			`python3 -c "s=open('tracked.txt', 'rb', buffering=0).read(); open(o, 'w').write(s)"`}},
		// but a tracked path also named outside a read may reach the write
		{want: "deny", cmds: []string{
			`python3 -c "t=open('tracked.txt').read(); p='tracked.txt'; open(p, 'w').write(t)"`,
			`python3 -c "t=open('tracked.txt').read(); open('tracked.txt', 'w').write(t)"`,
			`python3 -c "t=open('tracked.txt').read(); save('tracked.txt', t); open(p, 'w')"`,
			"python3 - <<'E'\ndef sub(p):\n  t = open(p).read()\n  open(p, 'w').write(t)\nsub('tracked.txt')\nE",
			"python3 - <<'E'\nfor p in ['new.txt', 'tracked.txt']:\n  open(p, 'w').write(open('in.txt').read())\nE",
			`python3 -c "f=open('tracked.txt', 'r+'); f.write('x'); open(o, 'w')"`,
			`python3 -c "open('tracked.txt', encoding='utf-8', mode='w').write('x')"`,
			`python3 -c "f=open('tracked.txt', mode='r+', encoding='utf-8'); open(o, 'w')"`,
			`python3 -c "import sys; open(sys.argv[1], mode='w')" tracked.txt`,
			"python3 - new.txt tracked.txt <<'E'\nimport sys\nopen(sys.argv[2], 'w')\nE",
			`python3 -c "import sys; open(sys.argv[1], 'w')" tracked.txt`}},
	},
	"ask-defaults-write": {
		{want: "ask", cmds: []string{"defaults write com.x k -bool false", "sudo defaults write /Library/Preferences/com.x k -int 1",
			"/usr/bin/defaults delete com.x k", "defaults -currentHost write com.x k 1", "defaults -host h import com.x f.plist",
			"defaults rename com.x a b", `bash -c "defaults write com.x k 1"`}},
		{want: "allow", cmds: []string{"defaults read com.x", "defaults read-type com.x k", "defaults domains", "defaults find x",
			"defaults export com.x -", "defaults -currentHost read com.x", `echo "defaults write com.x k 1"`}},
	},
	"ask-system-switch": {
		{want: "ask", cmds: []string{"just switch", "sudo darwin-rebuild switch --flake .", "nixos-rebuild switch", "nh darwin switch",
			"nh os switch .", "cd sub && just switch", `bash -c "just switch"`}},
		{want: "allow", cmds: []string{"just build", "nh darwin build", "darwin-rebuild build --flake .", "nix build", `echo "just switch"`,
			"just --show switch", "just -s switch"}},
		{want: "ask", cmds: []string{"just --show switch && just switch"}},
		// the recipe counts by what its dry run runs, not by its name
		{dir: "jb", want: "allow", cmds: []string{"just switch", "just -fjustfile switch", "just --justfile=justfile switch"}},
		{setup: func(f *fixture) { f.write("act/justfile", "deploy:\n    nh darwin switch\n") }, dir: "act", want: "ask", cmds: []string{"just deploy"}},
	},
	"ask-job-send": {
		{want: "ask", cmds: []string{"jobctl submit drw technology", "jobctl submit --ready", "jobctl submit code drw technology 12345678",
			"jobctl unsent 2026-10-25-nvidia", "jobctl apply https://x.co/1 --base canonical --submit", "jobctl apply https://x.co/1 --again",
			"jobctl batch q.tsv --submit", "node src/cli.ts submit drw", "src/cli.ts unsent x", "node --no-warnings src/cli.ts batch q.tsv --submit",
			"direnv exec . jobctl submit drw", "cd sub && jobctl submit drw | tail -1", `bash -c "jobctl submit drw"`,
			"for f in drw imc; do jobctl submit $f; done", "echo drw | xargs jobctl submit",
			`python3 -c "import os; os.system('jobctl submit drw')"`, `python3 -c "import subprocess as s; s.run(['jobctl', 'submit', 'drw'])"`,
			`node -e "require('child_process').execSync('jobctl apply u --submit')"`,
			// each of these still sends: code has no dry run, and a word that only looks like help is an argument
			"jobctl submit --dry-run code drw 12345678", "jobctl submit -- --help", "jobctl apply u --extra --help --submit",
			"jobctl submit --help; jobctl submit drw",
			// jobctl's own options come before the subcommand
			"jobctl --no-backup submit drw", "jobctl --no-backup unsent x", "jobctl --no-backup apply u --submit",
			"jobctl --no-backup batch q.tsv --submit", "node src/cli.ts --no-backup submit drw"}},
		// a subcommand the guard cannot see is the agent's to write out, not the user's to approve
		{want: "deny", reason: "Write each jobctl command out in full", cmds: []string{`jobctl "$cmd" drw`, `j() { jobctl "$@"; }; j ab snapshot`,
			`j() { direnv exec . jobctl "$@"; }; j ab snapshot -i | rg x`, `j() { jobctl "$@"; }; j submit drw`, `node src/cli.ts "$@"`}},
		{want: "allow", cmds: []string{"jobctl submit --help", "jobctl submit -h", "jobctl submit code --help", "jobctl unsent --help",
			"jobctl submit --dry-run drw", "jobctl submit drw --dry-run", "jobctl submit --ready --dry-run", "node src/cli.ts submit --help",
			"jobctl apply https://x.co/1 --base canonical", "jobctl batch q.tsv", "jobctl ready drw", "jobctl find submit", "jobctl --help",
			"rg -n 'jobctl submit' README.md", `git commit -m "say what jobctl submit does"`, "echo jobctl submit", "cat src/cli.ts",
			"jobctl --no-backup track sent x --role y --date -", "jobctl --no-backup submit --help"}},
	},
	"block-sudo-probe": {
		{env: map[string]string{"PATH": "{repo}/bin:{path}"}, want: "deny",
			cmds: []string{"sudo -n true", "sudo --non-interactive true", "sudo -u root -n true", "sudo -nv"}},
		{env: map[string]string{"PATH": "{repo}/bin:{path}"}, want: "deny", cmds: []string{"sudo -nu root true"}},
		{env: map[string]string{"PATH": "{repo}/bin:{path}"}, want: "allow", cmds: []string{"sudo true", "sudo -u nobody true", "sudo -unobody true"}},
	},
	"block-rm": {
		// every check reads what a git alias runs, as a git command or as shell code
		{setup: config(".", "alias.zap", "!rm f", "alias.dt", "difftool -x 'rm f'"), want: "deny", cmds: []string{"git zap", "git dt"}},
		{setup: config(".", "alias.dt", "difftool -x 'echo f'"), want: "allow", cmds: []string{"git dt"}},
		// an alias in a repo the guard cannot tell is unreadable, and so is one that is more than a plain command
		{setup: config(".", "alias.x", "commit; rm f"), want: "deny", reason: "git alias", cmds: []string{`cd "$d"; git zz`, "git x"}},
		{want: "allow", cmds: []string{`cd "$d"; git status`}},
		{want: "deny", cmds: []string{"rm f", "rm -rf /tmp/x", "/bin/rm f", "command rm f", "fd -0 . | xargs -0 rm", `bash -c "rm f"`,
			"sudo rm f", "doas rm f", "doas -u root rm f", "ionice -c 3 rm f", "chronic rm f", "unbuffer rm f", "watch rm f",
			"watch -n 1 'rm f'", "script -qc 'rm f' /dev/null", "coproc rm f", nestedRm(),
			// commands only the walk's control flow, wrapper options, or command-name rules reveal
			`builtin eval "rm f"`, `command eval "rm f"`, "c=" + shell.ShellQuote("rm -f nothing-here;") + "; eval $c$c$c$c$c$c",
			"sudo --user root rm f", "timeout --signal KILL 5 rm f", "nice --adjustment 5 rm f", "xargs --max-args 1 rm",
			"env -vC . rm f", `env -iS "rm f"`, "exec -a x rm f", `$'\x72m' f`, "$(printf rm) f", "R=rm; $R f",
			"f() { rm x; }; f", "cd sub & rm f", "for p in ls rm; do $p f; done",
			"fd . -x rm", "fd --exec rm", "command fd -Hx rm", "fd -X sudo rm {}", "fd -x sh -c 'rm {}'", "sudo fd -x rm"}},
		// scripts hidden behind -c options, other shells, $'...' escapes, a pipe named as a file, a runner's command string,
		// a variable the walk wrongly thinks it knows, or a wrapper the walk did not unwrap
		{want: "deny", cmds: []string{`bash -c -- "rm f"`, `bash -c -e "rm f"`, `zsh -c -x "rm f"`, `bash -c -o pipefail "rm f"`,
			"command rm -v f", `ksh -c "rm f"`, `mksh -c "rm f"`, `fish -c "rm f"`, `tcsh -c "rm f"`, `csh -c "rm f"`,
			`bash -c $'rm\x20f'`, `eval $'rm\x20f'`, `bash /dev/stdin <<<"rm f"`, "bash <(echo rm f)", `source /dev/stdin <<<"rm f"`,
			". <(echo rm f)", "echo rm f | bash /dev/stdin",
			`git -c core.fsmonitor="rm f" status`, `git -c diff.external="rm f" diff`, `GIT_PAGER="rm f" git log`,
			`env GIT_PAGER="rm f" git log`, `export GIT_PAGER="rm f"`, "git submodule foreach 'rm f'", "git bisect run rm f",
			`tmux -L x new-session -d "rm f"`, "tmux -L x split-window -t a 'rm f'", `tmux -L x if-shell true 'run-shell "rm f"'`,
			`trap "rm f" EXIT`, `bash -c 'x=1; rm f'`, `sh -c "d=x rm f"`,
			`BASH_ENV=/dev/stdin bash -c true <<<"rm f"`, "echo *(e:'rm f':)", "x='$(rm f)'; echo ${(e)x}",
			"x=; : ${x:=rm}; $x f", "x=ls; print -v x rm; $x f", "export x=ls; env x=rm sh -c '$x f'", `x="rm f"; $x`,
			"/usr/bin/env -P /bin rm f", "arch -arm64 rm f", `sandbox-exec -p "(version 1)" rm f`, "script -q /dev/null rm f",
			"- rm f", `nix run nixpkgs#bash -- -c "rm f"`, "echo rm f | xargs env", "echo rm f | xargs -I@ sh -c @",
			"echo 'rm f' | sudo -s", "echo 'rm f' | nix develop", "just --command rm f", "just -c rm f",
			// options read the way the program reads them: clusters, values, and options it takes after -c
			`echo "rm f" | bash -es x`, `echo "rm f" | bash --rcfile x`,
			`printf "rm f" | xargs -0I{} sh -c "{}"`, "env -a harmless rm f", `tcsh -V -c "rm f"`,
			// runners, a git command option, and awk or sed code that runs a command
			"uv run rm f", "npx rm f", "pnpm exec rm f", "poetry run rm f", "uvx rm f", `git difftool -y -x "rm f" HEAD`,
			`awk 'BEGIN { system("rm f") }'`, `awk '{ print | "sh" }' f`, "sed 'e rm f' x",
			// gawk takes program text, include files, and extensions through options the guard cannot read
			`awk -e 'BEGIN{system("rm f")}'`, `awk --source='BEGIN{system("rm f")}'`, `awk -i inplace '{print}' f`,
			// a runner's global options come before its subcommand
			"uv -q run rm f", "uv --offline run rm f", "uv --directory x run rm f", "pnpm --silent exec rm f", "poetry -q run rm f",
			// -- ends a runner's options, and the command after it still runs
			"uv run -- rm f", "pnpm exec -- rm f", "poetry run -- rm f", "yarn dlx -- rm f", "uv run --with x -- rm f",
			// every find action runs, not only the first
			`find . -exec true \; -exec rm f \;`, `find . -name x -ok true \; -execdir rm f +`,
			// help counts only among a shell's own leading options, so a script's --help argument still runs it
			`echo "rm f" | bash -s -- --help`, `echo "rm f" | bash -s x --version`,
			// --help as an option's value is not help: nix develop still reads the shell from the pipe
			`echo "rm f" | nix develop --arg x --help`, `echo "rm f" | nix develop --argstr x --version`,
			`echo "rm f" | nix develop --set-env-var X --help`, `echo "rm f" | nix develop --redirect a --help`,
			`echo "rm f" | nix develop -k --help`, `echo "rm f" | nix shell nixpkgs#bash --set-env-var X --help`,
			`echo "rm f" | nix shell nixpkgs#bash -k --help`,
			// source passes its words after the file to the script, so --help is the script's
			`echo "rm f" | source /dev/stdin --help`, `echo "rm f" | . /dev/stdin --version`,
			// text typed into a pane runs when the line ends, so it is checked as a script
			"tmux -L x send-keys -t s 'rm f' Enter", "tmux -L x send -t s rm Space f Enter", "rex send 'rm f'",
			// tmux reads a unique prefix of a command's name as that command
			"tmux -L x run-sh 'rm f'", "tmux -L x new-w 'rm f'", "tmux -L x send-k -t s 'rm f' Enter", "tmux -L x split-w 'rm f'",
			"tmux -L x new-s -d 'rm f'", "tmux -L x display-po 'rm f'",
			"rex send -b x 'echo hi; rm f'"}},
		{want: "allow", cmds: []string{"script -q out.log", "trap - EXIT", "trap '' INT", "GIT_EDITOR=true git rebase --continue",
			"GIT_PAGER=cat git log", "tmux -L x new-session -d nvim", "xargs -I@ echo @", "bash -c 'echo hi' arg0", "command -v rm",
			`x="a b"; echo $x`, "bash -c 'x=1; echo $x'", `nix develop --command bash -c 'x=$(echo a); echo "$x"'`,
			"git -c user.name=x status", "ksh --version", "nix develop -c true", "echo x | sudo tee f",
			"python3 <<'EOF'\nprint(1)\nEOF", "python3 script.py", "python3 -c 'print(1)'", "node --version", "perl -ne 'print' f",
			"python3 -m json.tool f", "awk '{print $1}' f", "sed -n p f", "env -i git status", "uv run pytest",
			"uv -q run pytest", "uv sync", "pnpm install", "find . -name x -exec echo {} \\;", "bash --help", "python3 --version",
			"nix develop --help", "nix shell --version", `echo x | nix --help develop`, `echo x | nix --version shell`,
			"tmux -L x send-keys -t s 'echo hi' Enter", "rex send 'echo hi'", "rg -n 'rm f' .",
			// letters inside an address, a replacement, or appended text are not commands
			"sed -n '/error/p' f", "sed 's|where|there|' f", "sed 'y/abc/xyz/' f", "sed '/^$/d' f", "sed -e 's/a/b/g;s/c/d/' f",
			"sed '1i hello world' f", "sed -n '/start/,/end/p' f", "sed '/re/!s/we/re/2' f", "sed -n '$=' f", "sed ':a;N;$!ba;s/\\n/ /g' f",
			// IFS set for one read, or a changed IFS beside quoted expansions, splits nothing the walk reads
			`while IFS= read -r l; do echo "$l"; done < f`, `IFS=$'\n'; for f in a b; do echo "$f"; done`, "alias ll='ls -l'; echo hi",
			// display is display-message's alias, not a prefix of display-popup
			"tmux -L x display 'rm f'", "tmux -L x list-sessions", "tmux -L x set -g status off",
			// a > or | inside an awk string literal is text, not a redirect or a pipe
			`awk '{printf "lines>300=%d\n", x}' f`, `awk '{print length($0) "\t" NR}' f | sort -rn`,
			`awk '{n=length($0); if(n>300)l++} END{printf "nonblank=%d lines>300=%d\n", c, l}' f`,
			`awk 'BEGIN{printf "a|b system(x)\n"}'`,
			// nor inside an awk regex literal
			`awk -F'\t' '{print NF, ($0 ~ /\|/)}' f`, `awk '/a|b/ {print}' f`, `awk '$2 !~ /x>y/' f`}},
		{want: "deny", cmds: []string{`awk '/x/ { print | "sh" }' f`, `awk '{ n = a / b; print | "sh" }' f`}},
		// an interpreter reading its program from a pipe hides it, as a script file does, so it runs unless the command looks risky
		{want: "allow", cmds: []string{"echo 'import os' | python3", "cat x.js | node -", `echo "print(1)" | python3 -E`}},
		{want: "deny", cmds: []string{"echo 'import os; os.remove(\"f\")' | python3", "cat rm.js | xargs rm"}},
		// zsh -n parses but runs nothing, and a quoted "(...)" is text, not a glob qualifier that runs code
		{want: "allow", cmds: []string{"zsh -n script.zsh", "for f in x.zsh; do zsh -n \"$f\"; done", `zsh -n "$(ls)"`,
			`echo "(no source_up / parent refs)"`, `echo "(e.g. x)"`, `echo "(a e_ b)"`}},
		// the (e) expansion flag runs code even inside quotes, and a real glob qualifier still denies
		{want: "deny", cmds: []string{`x='$(rm f)'; echo "${(e)x}"`, "echo *(e:'rm f':)"}},
		// the default lists run under pi as under claude
		{harness: "pi", want: "deny", cmds: []string{"rm f"}},
		// a command the guard cannot parse is denied before any check runs
		{want: "deny", reason: "could not parse", cmds: []string{`echo "unterminated`}},
		// other tools that delete with no way back
		{want: "deny", cmds: []string{"unlink f", "sudo unlink f", "find . -name x -delete", "fd -0 x | xargs -0 unlink",
			"rsync -a --delete src/ dst/", "rsync -a --delete-after src/ dst/", "rsync --del src/ dst/", "rsync --remove-source-files a b",
			"rsync --remove-sent-files a b", "rsync --remove-sent a b",
			// a path names a file, which a case-insensitive filesystem finds under any case
			"/bin/RM foo", "/usr/bin/ENV rm foo",
			// env runs the first -S, xargs -i and a bare --replace mean {}, and find -exec {} names its program by the match
			"env -S 'rm foo' -S 'echo hi'", "echo 'rm foo' | xargs -i sh -c {}", "echo 'rm foo' | xargs --replace sh -c {}",
			"echo 'rm foo' | xargs -i% sh -c %", "echo 'rm foo' | xargs --replace=% sh -c %", "find . -name rm -exec {} foo \\;",
			// getopt_long reads a unique prefix, so an option the guard may read as --split-string, --replace, or --command
			// gives a script it cannot see
			"env --sp='rm foo'", "env --sp 'rm foo'", "echo 'rm foo' | xargs --repl sh -c {}", "flock /tmp/l --comm 'rm foo'",
			"script -q --comm 'rm foo' /dev/null",
			// a prefix of a wrapper's value option, as --uns for --unset, may take the next word, so the command start is unknown
			"env -i --uns X rm foo", "timeout --kill 5 10 rm foo",
			// a variable the loop body assigns may hold any value on a later pass, even one equal to its value before the loop
			"a=echo; b=echo; for i in 1 2 3; do $a foo; a=$b; b=rm; done", "a=echo; b=echo; while true; do $a foo; a=$b; b=rm; done",
			// watch and git submodule foreach run their words as a script, NAME=value first or not
			"watch 'A=1 rm foo'", "git submodule foreach 'A=1 rm foo'",
			// a function or alias set through zsh's functions or aliases arrays, or the alias builtin, runs code the walk
			// cannot see, and a changed IFS splits an unquoted expansion where the walk does not
			"functions[ls]='rm foo'; ls", "aliases[ls]='rm foo'\nls", "alias ls='rm foo'\nls", "functions[$n]='rm foo'; ls",
			`IFS=/; x="rm/foo"; $x`,
			// sed runs every -e, so a later one's e command is hidden
			"sed -e p -e '1e rm foo' f", "sed -e '1e rm foo' -e p f",
			// e after any address, and as an s flag with any delimiter
			"sed '/x/,/y/e rm foo' f", "sed 's|a|rm foo|e' f", "sed '1~2e rm foo' f", "sed '$!e rm foo' f", "sed '/x/I e rm foo' f",
			"sed '\\,x,e rm foo' f", "sed 's/a/b/;e rm foo' f", "sed '/a/{e rm foo\n}' f",
			// a prefix of --delete or --remove-source-files may be read as that option
			"rsync --dele src/ dst/", "rsync --remove a b",
			// --partial and --backup are flags that also start --partial-dir and --backup-dir
			"rsync -a --partial --delete src/ dst/", "rsync -a --backup --delete src/ dst/"}},
		// a var set on an && right side is its value or empty, and the call is checked under both:
		// empty makes the next word the program
		{want: "allow", cmds: []string{`cd sub && c=ls; $c -la .git/`, `cd sub && c=ls; $c f; git status`,
			"x=${y:-ls}; $x f"}},
		{want: "deny", reason: "Agents never run rm", cmds: []string{`cd sub && c=echo; $c rm -rf x`, "x=; $x rm f",
			"x=${y:-rm}; $x f", "x=${y:+rm}; $x f", "${y:-rm} f", "${y-rm} f"}},
		// y may hold anything, which the hidden-name check denies first
		{want: "deny", cmds: []string{"x=${y:=rm}; $x f"}},
		{want: "allow", cmds: []string{"find . -name x", "rsync -a src/ dst/", "rsync -an --exclude x src/ dst/"}},
		{want: "allow", cmds: []string{"trash f", "git rm f", "echo rm", "watch -n 1 ls", "chronic ls", "[ -f x ] && echo y",
			`"$HOME/bin/tool" x`, "f() { echo; }; f"}},
	},
	"block-gh-short-sha": {
		{want: "deny", cmds: []string{"gh run list --commit b23e2a2d", "gh run ls -c b23e2a2d", "gh run list --commit=b23e2a2d --json databaseId",
			"gh run list -R o/r --commit abc1234"}},
		// a short hash the shell fills in from git
		{want: "deny", cmds: []string{`gh run list --commit "$(git rev-parse --short HEAD)"`, "gh run list --commit `git rev-parse --short=7 HEAD`",
			`sha=$(git rev-parse --short HEAD); gh run list --commit "$sha"`, `gh run list -c "$(git log -1 --format=%h)"`}},
		// a full sha-1 or sha-256 hash, one the shell fills in, and no --commit at all
		{want: "allow", cmds: []string{"gh run list --commit b23e2a2d6e5a1f0c4b3d2e1f0a9b8c7d6e5f4a3b", `gh run list --commit "$(git rev-parse HEAD)"`,
			`gh run list --commit "$sha"`, "gh run list", "gh run list --commit " + strings.Repeat("ab", 32), "gh pr list --commit abc",
			`git status --short && gh run list --commit "$(git rev-parse HEAD)"`,
			// a short hash made for something else, beside the full one
			`git rev-parse --short HEAD; gh run list --commit "$(git rev-parse HEAD)"`,
			`git log -1 --format=%h; sha=$(git rev-parse HEAD); gh run list --commit "$sha"`,
			`git log -1 --format=%h; gh run list --commit "$(git log -1 --format=%H)"`}},
		{want: "deny", cmds: []string{`cd "$(git rev-parse --show-toplevel)"; gh run list --commit "$(git rev-parse --short HEAD)"`}},
	},
	"block-mux-kill": {
		{want: "deny", cmds: []string{"tmux kill-server", "tmux kill-session -t main", "tmux killp -t 1", "TMUX_TMPDIR=/tmp/x tmux kill-server",
			"pkill tmux", "killall tmux", `bash -c "tmux kill-server"`, "tmux -L default kill-server", "pkill tm[u]x",
			"pkill -f 'tmux.*'", "killall -m tmu."}},
		// the user's default socket, a variable socket, a kill of tmux's pids, a respawn that kills the pane's process,
		// and a kill inside a command tmux runs
		{want: "deny", cmds: []string{"tmux -S /private/tmp/tmux-501/default kill-server", `tmux -S "${TMUX%%,*}" kill-session -t main`,
			"kill $(pgrep tmux)", "pgrep tmux | xargs kill", "tmux respawn-pane -k -t main", "tmux respawn-pane -kt main", "tmux run-shell 'tmux kill-server'",
			"tmux if-shell true '' kill-server",
			// --help spares only the tmux command it belongs to, and --help as an option's value is no help
			`tmux kill-server \; set-option -g @x --help`, `tmux kill-session -t main \; set-environment X --help`,
			"tmux kill-server ';' list-sessions --help", "tmux set-option -g @x --help ';' kill-server", "tmux kill-session -t --help",
			// a semicolon at the end of a word also ends a tmux command
			`tmux killp\; ls`, `tmux killw\;`, "tmux 'killp;' ls", "tmux 'kill-server;' ls --help",
			// scratch rm kills the tmux and rex sessions inside the folder it trashes
			"scratch rm", "scratch rm ~/dev/scratch/x", "cd ~/dev/scratch/x && scratch rm"}},
		{want: "allow", cmds: []string{"scratch", "scratch --help"}},
		// a --help or --version invocation prints and kills nothing. bare `rex server stop` still denies (below)
		{want: "allow", cmds: []string{"rex block close --help", "rex server stop --help", "rex window close --help",
			"rex session kill --help", "rex kill --help", "rex --version", "tmux kill-server --help",
			"tmux kill-session -t main --help", "tmux set-option -g @x y ';' kill-server --help"}},
		{want: "allow", cmds: []string{"tmux -L agent kill-server", "tmux -Lagent kill-session -t main", "tmux -S /tmp/s kill-server",
			"tmux ls", "pkill node", "pkill -u eric node", "pgrep tmux", "tmux -L agent respawn-pane -k -t x", "kill $(pgrep node)",
			// tmux reads a semicolon inside a word, or one escaped for tmux, as text
			"tmux send-keys -t s 'a;b' Enter", `tmux send-keys -t s 'killp\;' Enter`}},
		{want: "deny", cmds: []string{"rex kill main", "rex session kill main", "rex -S narwhal kill main", "rex --timeout 5s kill x",
			`rex block close -s "$REX_SESSION" block:1`, "rex window close window:1", "rex server stop", "rex do pane.close",
			"rex -C studio do client.tab.close", "rex do session.close", "rex do confirm_close_tab", "rex do -b block:1 pane.close",
			"rex -S 'unix:///Users/eric/Library/Application%20Support/rex/server.sock' kill x", "pkill rex", "killall 'Rex'",
			"pkill -f 're[x]'", "rex kill agent-a main", "rex kill my-agent-x", "rex block close session:1",
			"rex session kill agent", "rex kill",
			// rex api and Lua reach the same actions
			"rex api call -s main session.destroy", `rex api call block.close '{"block_id":"block:1"}'`, "rex api call server.stop",
			"rex api call session.close_window", `rex do -e 'rex.call("session.destroy", {session_id="x"})'`, "rex do - < kill.lua"}},
		{want: "allow", cmds: []string{"rex ls", "rex new x", "rex split --split=right", "rex do popup_closed", "rex do session.select",
			"rex do -e 'return 1'", "rex -S unix:///tmp/agent.sock kill x", "rex --server=/tmp/agent.sock block close block:1",
			"rex block inspect block:1", "rex capture -b block:1", "rex kill agent-popup", "rex kill agent-a agent-b",
			"rex session kill agent-x", `rex block close -s "$REX_SESSION" agent-codex`, "rex window close agent-w",
			"rex api ls", "rex api call session.list", `rex do -e 'return rex.call("session.list")'`}},
		// a REX_SERVER set on the call names the server as -S does
		{want: "allow", cmds: []string{"REX_SERVER=unix:///Users/eric/nixos-config/.eric/scratch/x/s1.sock rex server stop",
			"env REX_SERVER=/tmp/agent.sock rex kill x"}},
		{want: "deny", cmds: []string{`REX_SERVER="$HOME/Library/Application Support/rex/server.sock" rex server stop`,
			"REX_SERVER='unix:///Users/eric/Library/Application%20Support/rex/server.sock' rex server stop",
			"REX_SERVER=narwhal rex server stop", "REX_SERVER=/tmp/agent.sock rex -S narwhal kill x"}},
	},
	"block-direnv-exec": {
		// the fixture's uname stub stands for a program the loaded environment puts on PATH
		{setup: envrcs, env: direnvLoaded, want: "deny", reason: "Run `uname` without direnv exec", cmds: []string{"direnv exec . uname -a",
			"cd sub && direnv exec .. uname | head -3"}},
		// npx is what direnv exec runs, so the tool behind it need not be on PATH
		{setup: envrcs, env: direnvLoaded, want: "deny", cmds: []string{"direnv exec {repo} npx agent-guard-no-such-tool",
			// a folder with no .envrc of its own is in the one above it
			"direnv exec ./home uname"}},
		// another project's environment, and a program this one lacks
		{setup: envrcs, env: direnvLoaded, want: "allow", cmds: []string{"direnv exec ./sub uname", "cd sub && direnv exec . uname",
			"direnv exec . agent-guard-no-such-tool", "uname", "direnv allow ."}},
		// a shell with no environment loaded has no other way in
		{setup: envrcs, env: map[string]string{"PATH": "{repo}/bin", "DIRENV_FILE": ""}, want: "allow", cmds: []string{"direnv exec . uname"}},
	},
	"warn-nix-shell-installed": {
		// the fixture's uname stub is on this PATH, so fetching uname through nix shell is wasted
		{env: map[string]string{"PATH": "{repo}/bin"}, want: "warn", cmds: []string{"nix shell nixpkgs#coreutils --command uname",
			"nix shell nixpkgs#a nixpkgs#b --command uname x", "cd /tmp && nix shell nixpkgs#coreutils -c uname"}},
		{want: "allow", cmds: []string{"nix shell nixpkgs#x --command agent-guard-no-such-tool", "sh -c true", "nix build .",
			"nix run nixpkgs#hello",
			// a shell under nix shell runs tools the packages supply
			"nix shell nixpkgs#go --command sh -c 'go test ./...'", "nix shell nixpkgs#go -c bash -c 'go vet ./...'"}},
	},
	"block-exec-flags": {
		{want: "deny", cmds: []string{"fd --exec-batch=rm", "fd -xrm", `fd -x echo \; -x rm`, "fd . -x", "rg --pre sh x .",
			"rg --pre=./p x", "sort -o out in", "sort -oout in", "sort --output=out in", "sort --output out in", "tree -o out",
			"git diff --output=/tmp/x", "git log --output /tmp/x", "git -C . show --output=/tmp/x", "fd -x sort -o out",
			"sort -S 1K --compress-program=./c in", "sort --compress-program ./c in", "rg --hostname-bin=./p --hyperlink-format=default x .",
			"rg --hostname-bin ./p x", "sort -mo out a b", "tree -fo out", "uniq in out",
			// a prefix of --compress-program, which sort reads as that option
			"sort --compress=gzip x",
			// git grep -O opens the matches in a pager it runs
			"git grep -O foo", "git grep -Ovim foo", "git grep --open-files-in-pager=vim foo", "git grep --open-files foo"}},
		// an allow rule approves sed -n, and these write, run a command, or hide the program
		{want: "deny", reason: "--sandbox", cmds: []string{"sed -n -i 1,5p f", "sed -n --in-place=.bak p f", "sed -n --in-pl p f",
			"sed -n p f -i", "sed -n 'w out' f", "sed -n 's/a/b/w out' f", "sed -n '1e id' f", "sed -n 's/a/id/e' f",
			"sed -n -e p -e 'w out' f", "sed -n -f prog f", "timeout 5 sed -n 'w out' f", "cat f | sed -n 'w out'",
			`n=$(cat c); sed -n "${n}p" f`, "sed -n --sandbox -i p f"}},
		{want: "allow", cmds: []string{"sed -n 1,5p f", "sed -n '/a/,/b/p' f", "sed -n -e 1p -e '$p' f", "sed -n 's/^x: //p' f",
			"sed -n '$=' f", "sed -n 5q f", `sed -n "$((n+1)),\$p" f`, "for i in 1 2; do sed -n ${i}p f; done",
			`n=$(cat c); sed -n --sandbox "${n}p" f`,
			// no rule approves these, so auto mode checks them
			"sed -i s/a/b/ f", "sed -i -n 1,5p f", "sed 's/a/b/w out' f"}},
		{want: "allow", cmds: []string{"fd -e nix .", "fd -t x .", "fd -tx .", "rg -n foo .", "rg --pretty foo", "sort -u in", "tree -L 2",
			"git diff --stat", "git log --oneline", "git diff -- --output", "sort -m a b", "rg --hyperlink-format=default x .", "uniq -c in",
			"git grep -n foo", "git grep --no-open-files-in-pager foo",
			"sort -k1,1 in",
			// the command fd runs is checked as its own call
			"fd -e png -X convert", "fd -Hx echo", "fd -1x echo", `fd -x wc -l \;`, "fd . src --exec rg -o x", "command fd -x echo"}},
	},
	// a relative write after a cd the guard cannot follow could land on any file, so it denies
	"block-unresolved-write": {
		{want: "deny", cmds: []string{`cd "$d" && echo x > f`, "cd $dir/sub && sed -i s/a/b/ f", `cd "$d"; cp /tmp/x out`,
			`cd "$d" && python3 -c "open(\"f\", \"w\")"`, `cd -- "${d:?}" && echo x > f`, `cd "$d" && truncate -s 0 a /tmp/b`,
			`cd "$d" && cp -t . /tmp/x`, `cd "$d" && dd if=/tmp/x of=f`,
			// a path built from a value the guard cannot know names no file it can check
			"r=$(pwd); echo x > $r/tracked.txt", `echo x > "$(git rev-parse --show-toplevel)/f"`,
			// a prefix of a long option may be the one that names the target or the directory, so neither is known
			"cp --target .git a b", "cp --targ=.git a b", "mv -t /tmp --target .git a", "env --chd=.. truncate -s0 flake.nix",
			"sudo --chd=.. truncate -s0 flake.nix", "env -C sub --chd=.. truncate -s0 flake.nix", "sort --outp=tracked.txt in",
			// zsh reads ~name as the directory a variable of that name holds, as well as a user's home
			"d={real}; echo x > ~d/tracked.txt", "d=$(pwd); echo x > ~d/tracked.txt",
			// read, [[ =~ ]], getopts, zstyle -s, and select set variables to values the walk cannot see
			"REPLY=a; read; echo y > $REPLY", "read -r HOME <<< /tmp; echo x > $HOME/f", "MATCH=a; [[ $v =~ x ]]; echo y > $MATCH",
			"OPTARG=a; getopts x: o; echo y > $OPTARG", "v=a; zstyle -s ':x' y v; echo y > $v",
			"REPLY=a; select x in a b; do break; done; echo y > $REPLY"}},
		{want: "allow", cmds: []string{`cd "$d" && echo x > /tmp/abs`, `cd "$d" && rg x .`, `cd "$d" && make 2>/dev/null`,
			`cd "$d" && make 2>&1`, "cd sub && echo x > f", `cd "$d" && sed -i s/a/b/ /tmp/abs`,
			`d=sub; cd -- "${d:?}" && echo x > f`, `d=sub; cd "${d?}" && echo x > f`,
			`cd "$d" && python3 --version; rg -n 'write_text' /abs/src`, "echo x > $HOME/f"}},
		// a fresh directory from new-scratch.sh is new and untracked, so a write under it is safe
		{setup: scratchScript, env: map[string]string{"HOME": "{home}", "PATH": "{home}/.agents/bin:{path}"}, want: "allow",
			cmds: []string{`D=$(new-scratch.sh x); echo y > "$D/len.txt"`, `echo y > "$(new-scratch.sh x)/out.txt"`,
				`D=$(~/.agents/bin/new-scratch.sh x); sort in > "$D/s.txt"`, `D=$({home}/.agents/bin/new-scratch.sh x); echo y > "$D/a"`}},
		// only the canonical script with a plain topic makes such a directory, so any other one prints a path the guard cannot know
		{setup: func(f *fixture) {
			scratchScript(f)
			f.write("new-scratch.sh", "#!/bin/sh\necho .\n")
		}, env: map[string]string{"HOME": "{home}"}, want: "deny", cmds: []string{`D=$(./new-scratch.sh x); echo y > "$D/tracked.txt"`,
			`D=$(new-scratch.sh x); echo y > "$D/tracked.txt"`, `D=$(~/.agents/bin/new-scratch.sh ../..); echo y > "$D/tracked.txt"`,
			`D=$(~/.agents/bin/new-scratch.sh $t); echo y > "$D/tracked.txt"`, `D=$(HOME=/x ~/.agents/bin/new-scratch.sh x); echo y > "$D/tracked.txt"`}},
		// a .eric/scratch directory is untracked, so a dynamic file name under one is safe, even after an unknown cd
		{env: map[string]string{"HOME": "{repo}"}, want: "allow", cmds: []string{`echo y > ".eric/scratch/2026-01-01-x/f$(date +%s).txt"`,
			`echo y > .eric/scratch/2026-01-01-x/f$RANDOM.txt`, `sort in > "$HOME/.eric/scratch/2026-01-01-x/$(id -u).txt"`,
			`cd "$d" && echo y > .eric/scratch/2026-01-01-x/f$(date +%s).txt`,
			// a bare dynamic name after a cd into scratch, and $PWD, which is the directory the guard followed
			`cd .eric/scratch/2026-01-01-x && for n in 1 2; do echo y > "out-$n.txt"; done`,
			`cd .eric/scratch/2026-01-01-x && L=$PWD/a.log; echo y > "$L"`}},
		// a bare dynamic name outside scratch, or after a cd the guard cannot follow, is not placed
		{want: "deny", cmds: []string{`echo y > "f$RANDOM.txt"`, `cd "$d" && echo y > "f$RANDOM.txt"`}},
		// a path that climbs out of scratch is not placed, so it still denies
		{want: "deny", cmds: []string{`echo y > ".eric/scratch/x/../../tracked$(date).txt"`}},
		// the part of the path before the value is in scratch. the value could still climb out with .., which no real command has done
		{env: map[string]string{"HOME": "{repo}"}, want: "allow", cmds: []string{`echo y > ".eric/scratch/$(date +%F)/f.txt"`,
			`echo y > .eric/scratch/2026-01-01-x/$v`, `v=$(cat n); echo y > ".eric/scratch/2026-01-01-x/$v"`,
			`echo y > ".eric/scratch/2026-01-01-x/f$(cat n)"`, `cp a ".eric/scratch/2026-01-01-x/$v"`}},
		// a var set on the && right side keeps its literal (the cd-ok world) and is checked empty (cd failed),
		// so a redirect under it resolves instead of reading as a value the guard cannot know
		{want: "allow", cmds: []string{`cd sub && d=inner; echo x > "$d/new.txt"`, `cd sub && out=note.txt; echo x > "$out"`,
			// re-setting the same literal on a second conditional branch keeps it resolvable, not unknown
			`cd sub && d=inner; cd sub && d=inner; echo x > "$d/new.txt"`,
			// ${d:?} stops the command where d is empty, so only the literal is left
			`cd sub && d=inner; echo x > "${d:?}/new.txt"`, `true && d=sub; cd -- "${d:?}" && echo x > new.txt`}},
		// a loop over literal words is checked once for each of them
		{want: "allow", cmds: []string{"for h in a b; do jq . in | tee l.txt > $h.json; done",
			`for f in sub/a "sub/b"; do python3 x.py < "$f" > "$f.out"; done`, `for d in a b; do (cd $d && echo x > f); done`,
			"L='a b'; for h in $L; do echo x > $h.json; done", "for a in x y; do for b in 1 2; do echo x > $a$b.txt; done; done"}},
		{want: "deny", cmds: []string{"for h in $(cat l); do echo x > $h.json; done", "for h in a $v; do echo x > $h.json; done",
			"for f in *.nix; do echo x > $f.out; done", "for h in; do echo x > $h.json; done",
			// the loop may stop at any of its values
			"for f in a b; do out=$f; true && break; done; echo x > $out", "for f in a b c; do out=$f; true && break; done; echo x > $out",
			// past the cap, the value stays unknown
			"for f in " + strings.Repeat("a ", 17) + "; do echo x > $f.txt; done"}},
		// the deny names the real cause: a phantom cd, or a value the path is built from
		{want: "deny", reason: "after a cd", cmds: []string{`cd "$d" && echo x > f`}},
		{want: "deny", reason: "built from a value", cmds: []string{"r=$(pwd); echo x > $r/f", `echo x > "$(git rev-parse --show-toplevel)/f"`}},
	},
	"treefmt-on-edit": {
		{want: "quiet", files: []string{"tracked.txt"}},
	},
	"warn-comment-block": {
		{want: "warn", files: []string{"comments.ts"}, edits: "// one\n// two\n// three\n// four"},
		{harness: "pi", want: "warn", files: []string{"comments.ts"}, edits: "// one\n// two\n// three\n// four"},
		{want: "warn", files: []string{"comments.lua"}, edits: "-- one\n-- two\n-- three\n-- four"},
		{want: "quiet", files: []string{"comments.lua"}, edits: "-- one\n-- two\nlocal x = 1"},
		{want: "quiet", files: []string{"comments.ts"}, edits: "// one\n// two\ncode"},
		{want: "quiet", files: []string{"header.sh"}, content: "#!/usr/bin/env bash\n# one\n# two\n# three\n# four\ncode"},
		{want: "warn", files: []string{"header.sh"}, content: "#!/usr/bin/env bash\n# one\n# two\n# three\n# four\ncode\n# a\n# b\n# c\n# d"},
	},
}

func TestChecks(t *testing.T) {
	for check, groups := range cases {
		post := slices.ContainsFunc(postChecks, func(c postCheck) bool { return c.name == check })
		t.Run(check, func(t *testing.T) {
			for i, g := range groups {
				t.Run(g.name(i), func(t *testing.T) { g.run(t, check, post) })
			}
		})
	}
}

func TestEveryCheckHasCases(t *testing.T) {
	var names []string
	for _, c := range preChecks {
		names = append(names, c.name)
	}
	for _, c := range postChecks {
		names = append(names, c.name)
	}
	for _, n := range names {
		if len(cases[n]) == 0 {
			t.Errorf("no cases for the check %s", n)
		}
	}
	for n := range cases {
		if !slices.Contains(names, n) {
			t.Errorf("cases name %s, which is not a check", n)
		}
	}
}

// the trailer goes and the message stays, in a -m with real newlines, inline, and in a heredoc
func TestStripAttributionRewrites(t *testing.T) {
	robot := string(rune(0x1F916))
	for _, tc := range []struct{ cmd, keeps string }{
		{"git commit -m 'subject\n\nCo-Authored-By: Claude <noreply@anthropic.com>'", "git commit -m 'subject"},
		{`git commit -m "fix parser. Co-Authored-By: Claude"`, "fix parser."},
		{"git commit -F - <<'EOF'\nadd the thing\n\nbody line\n\n" + robot + " Generated with [Claude Code](https://claude.com/claude-code)\n\nCo-Authored-By: Claude <noreply@anthropic.com>\nEOF",
			"add the thing\n\nbody line"},
		// -m in a cluster, and a message from a cat heredoc inside -m
		{"git commit -am 'fix\n\nCo-Authored-By: Claude <noreply@anthropic.com>'", "git commit -am 'fix"},
		{"git commit -m \"$(cat <<'EOF'\nsubject\n\nCo-Authored-By: Claude <noreply@anthropic.com>\nEOF\n)\"", "subject"},
	} {
		o := runPreHook(t, "claude", cmdInput(t.TempDir(), tc.cmd), "strip-claude-attribution")
		if o.command == nil || !strings.Contains(*o.command, tc.keeps) ||
			slices.ContainsFunc([]string{"co-authored-by", "generated with", robot}, func(s string) bool { return strings.Contains(strings.ToLower(*o.command), s) }) {
			t.Errorf("%q rewrote to %v", tc.cmd, o.command)
		}
	}
}

// with agent commits on, block-agent-commit allows the commit, so the full pre stack still reaches
// block-smart-punct, which denies an em dash in the message
func TestSmartPunctInCommitMessage(t *testing.T) {
	f := newFixture(t)
	config(".", "eric-agent.commit", "on")(f)
	in := cmdInput(f.repo, "git commit -m 'fix "+string(rune(0x2014))+" bug'")
	in["tool_name"] = "Bash"
	if o := runPreHook(t, "claude", in); o.kind != "deny" || o.reason != smartPunctMsg {
		t.Errorf("got %q (%s), want deny with the smart punctuation message", o.kind, o.reason)
	}
}

// a dry run that hangs cannot stall the guard
func TestJustDryRunHasDeadline(t *testing.T) {
	f := newFixture(t)
	f.write("bin/just", "#!/bin/sh\nexec sleep 8\n")
	t.Setenv("PATH", f.repo+"/bin:"+os.Getenv("PATH"))
	start := time.Now()
	runPreHook(t, "claude", cmdInput(filepath.Join(f.repo, "jb"), "just build"), "git-add-before-nix")
	if took := time.Since(start); took > 6*time.Second {
		t.Errorf("the dry run took %s, past its deadline", took)
	}
}

// one call's checks share one dry run of a recipe, so the guard starts just once per recipe
func TestJustDryRunOncePerCall(t *testing.T) {
	just, err := exec.LookPath("just")
	if err != nil {
		t.Skip("just is not on PATH")
	}
	f := newFixture(t)
	f.write("bin/just", "#!/bin/sh\necho run >> "+f.real+"/just.log\nexec "+just+" \"$@\"\n")
	f.write("act/justfile", "deploy:\n    nh darwin switch\n")
	t.Setenv("PATH", f.repo+"/bin:"+os.Getenv("PATH"))
	runPreHook(t, "claude", cmdInput(filepath.Join(f.repo, "act"), "just deploy"), "git-add-before-nix", "ask-system-switch")
	got, _ := os.ReadFile(filepath.Join(f.real, "just.log"))
	if n := strings.Count(string(got), "run"); n != 1 {
		t.Errorf("just ran %d times, want 1", n)
	}
}

// the dry run that judges a just recipe passes only the justfile and the recipes, so the agent's own options never run
func TestJustDryRunRunsNothing(t *testing.T) {
	if _, err := exec.LookPath("just"); err != nil {
		t.Skip("just is not on PATH")
	}
	f := newFixture(t)
	for _, cmd := range []string{"just --command touch {real}/ran", "just -c touch {real}/ran", "just --init", "just --edit"} {
		runPreHook(t, "claude", cmdInput(filepath.Join(f.repo, "jb"), f.expand(cmd)), "git-add-before-nix")
	}
	if workspace.Exists(filepath.Join(f.real, "ran")) {
		t.Error("the check ran the agent's just --command")
	}
	if got, _ := os.ReadFile(filepath.Join(f.real, "jb/justfile")); !strings.Contains(string(got), "latexmk") {
		t.Errorf("the justfile changed: %q", got)
	}
}

// pi sends each edit's new text, and two short comments in two edits are not one long block
func TestWarnCommentBlockEdits(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "m.ts")
	writeFile(t, f, "code\n// a\n// b\ncode\n// c\n// d\n")
	in := map[string]any{"cwd": dir, "tool_input": map[string]any{"file_path": f, "edits": []any{
		map[string]any{"new_string": "// a\n// b"}, map[string]any{"new_string": "// c\n// d"}}}}
	raw, _ := json.Marshal(in)
	var stderr bytes.Buffer
	if code := run([]string{"post", "pi", "warn-comment-block"}, bytes.NewReader(raw), io.Discard, &stderr); code != 0 {
		t.Errorf("exit %d: %s", code, stderr.String())
	}
}

// the warning names the line the added block ends on, even when a short line like # appears earlier
func TestWarnCommentBlockLocation(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "loc.sh")
	block := "# one\n# two\n# three\n#"
	writeFile(t, f, "#\ncode\n"+block+"\ncode\n")
	raw, _ := json.Marshal(map[string]any{"cwd": dir, "tool_input": map[string]any{"file_path": f, "new_string": block}})
	var stderr bytes.Buffer
	run([]string{"post", "claude", "warn-comment-block"}, bytes.NewReader(raw), io.Discard, &stderr)
	if !strings.Contains(stderr.String(), f+":6") {
		t.Errorf("got %q, want the block's last line, %s:6", stderr.String(), f)
	}
}

// direnvRepo is an allowed direnv folder whose .envrc puts a stub treefmt running script on PATH
func direnvRepo(t *testing.T, script string) string {
	t.Helper()
	if _, err := exec.LookPath("direnv"); err != nil {
		t.Skip("direnv is not on PATH")
	}
	// direnv exec does not match an allow made through a symlinked path like /tmp
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for path, content := range map[string]string{".envrc": "PATH_add bin\n", "bin/treefmt": "#!/bin/sh\n" + script, "file.txt": "raw\n"} {
		writeFile(t, filepath.Join(dir, path), content)
	}
	// a private direnv allow list and config keep the user's direnv state out of the test
	t.Setenv("XDG_DATA_HOME", dir+"/xdg")
	t.Setenv("XDG_CONFIG_HOME", dir+"/xdg")
	if out, err := exec.Command("direnv", "allow", dir).CombinedOutput(); err != nil {
		t.Fatalf("direnv allow: %v\n%s", err, out)
	}
	return dir
}

// a treefmt that hangs is given up on, so the edit's other post checks still report
func TestTreefmtOnEditGivesUp(t *testing.T) {
	dir := direnvRepo(t, "sleep 30\n")
	saved := treefmtTimeout
	defer func() { treefmtTimeout = saved }()
	treefmtTimeout = 2 * time.Second
	raw, _ := json.Marshal(map[string]any{"cwd": dir, "tool_input": map[string]any{"file_path": dir + "/file.txt", "content": ""}})
	start := time.Now()
	run([]string{"post", "claude", "treefmt-on-edit"}, bytes.NewReader(raw), io.Discard, io.Discard)
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("treefmt-on-edit took %v", took)
	}
}

// a push that is allowed or asked for does not let a gh write through
func TestPushDoesNotSkipGh(t *testing.T) {
	for _, mode := range []string{"on", "ask"} {
		f := newFixture(t)
		config(".", "eric-agent.push", mode)(f)
		if o := runPreHook(t, "claude", cmdInput(f.repo, "git push; gh pr merge 1"), "block-agent-push", "block-gh-write"); o.kind != "deny" || !strings.Contains(o.reason, "gh") {
			t.Errorf("push %s: got %q %q, want gh's deny", mode, o.kind, o.reason)
		}
	}
}

// macOS finds a bare program name under any case, so the guard folds it there. linux keeps it exact.
// cd and other builtins match only exactly, since zsh's builtins do
func TestProgramCase(t *testing.T) {
	f := newFixture(t)
	want := "allow"
	if runtime.GOOS == "darwin" {
		want = "deny"
	}
	for cmd, check := range map[string]string{"RM foo": "block-rm", "ENV rm foo": "block-rm", "GIT push": "block-agent-push",
		"Find . -delete": "block-rm"} {
		if o := runPreHook(t, "claude", cmdInput(f.repo, cmd), check); cmp.Or(o.kind, "allow") != want {
			t.Errorf("%s: got %q, want %s", cmd, o.kind, want)
		}
	}
	// CD is /usr/bin/cd on macOS, a child process, so the write stays in the repo
	if o := runPreHook(t, "claude", cmdInput(f.repo, "CD sub && echo x > tracked.txt"), "block-shell-edit"); o.kind != "deny" {
		t.Errorf("CD: got %q, want deny", o.kind)
	}
}

// the attribution rewrite comes with an ask in an ask repo
func TestAskKeepsRewrite(t *testing.T) {
	f := newFixture(t)
	config(".", "eric-agent.commit", "ask")(f)
	in := cmdInput(f.repo, "git commit -m 'x\n\nCo-Authored-By: Claude <noreply@anthropic.com>'")
	if o := runPreHook(t, "claude", in, "block-agent-commit", "strip-claude-attribution"); o.kind != "ask" || o.command == nil || strings.Contains(*o.command, "Co-Authored-By") {
		t.Errorf("got %s with %v", o.kind, o.command)
	}
}

// the default lists run for Monitor as for Bash
func TestMonitorRunsShellChecks(t *testing.T) {
	in := map[string]any{"cwd": t.TempDir(), "tool_name": "Monitor", "tool_input": map[string]any{"command": "rm f"}}
	if o := runPreHook(t, "claude", in); o.kind != "deny" {
		t.Errorf("got %q, want deny", o.kind)
	}
}

// a stub treefmt that rewrites the file and fails shows the hook ran it and still exits silently
func TestTreefmtOnEditRunsTreefmt(t *testing.T) {
	dir := direnvRepo(t, "printf \"formatted\\n\" >\"$1\"\nexit 1\n")
	raw, _ := json.Marshal(map[string]any{"cwd": dir, "tool_input": map[string]any{"command": "", "file_path": dir + "/file.txt", "content": ""}})
	var stdout bytes.Buffer
	if code := run([]string{"post", "claude", "treefmt-on-edit"}, bytes.NewReader(raw), &stdout, io.Discard); code != 0 || stdout.Len() > 0 {
		t.Errorf("exit %d, output %q", code, stdout.String())
	}
	if got, _ := os.ReadFile(dir + "/file.txt"); string(got) != "formatted\n" {
		t.Errorf("treefmt did not run: file holds %q", got)
	}
}

// a $HOME reached through a symlink is still skipped as a root
func TestTreefmtOnEditSkipsSymlinkedHome(t *testing.T) {
	dir := direnvRepo(t, "printf \"formatted\\n\" >\"$1\"\n")
	link := filepath.Join(t.TempDir(), "home")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", link)
	raw, _ := json.Marshal(map[string]any{"cwd": dir, "tool_input": map[string]any{"file_path": dir + "/file.txt", "content": ""}})
	run([]string{"post", "claude", "treefmt-on-edit"}, bytes.NewReader(raw), io.Discard, io.Discard)
	if got, _ := os.ReadFile(dir + "/file.txt"); string(got) != "raw\n" {
		t.Errorf("treefmt ran in $HOME: file holds %q", got)
	}
}

// a file in a repo outside the session's folder gets that repo's AGENTS.md once: as context on Read, as a deny on an edit
func TestRepoInstructions(t *testing.T) {
	f := newFixture(t)
	t.Setenv("HOME", f.home)
	other, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	inst := filepath.Join(other, "AGENTS.md")
	transcript := filepath.Join(t.TempDir(), "session.jsonl")
	for p, s := range map[string]string{inst: "other rules\n", other + "/sub/x.txt": "x\n", transcript: "{}\n"} {
		writeFile(t, p, s)
	}
	call := func(harness, tool, cwd string) outcome {
		in := map[string]any{"cwd": cwd, "tool_name": tool, "transcript_path": transcript,
			"tool_input": map[string]any{"file_path": other + "/sub/x.txt"}}
		return runPreHook(t, harness, in, "load-repo-instructions")
	}
	if o := call("claude", "Read", f.repo); o.kind != "" || !strings.Contains(o.context, "other rules") {
		t.Errorf("Read: got %q (%s), want context with the repo's AGENTS.md", o.kind, o.context)
	}
	for _, tool := range []string{"Edit", "Write"} {
		if o := call("claude", tool, f.repo); o.kind != "deny" || !strings.Contains(o.reason, "other rules") {
			t.Errorf("%s: got %q (%s), want deny with the repo's AGENTS.md", tool, o.kind, o.reason)
		}
	}
	// a session started in that repo, or below it, loaded the file already
	if o := call("claude", "Edit", other+"/sub"); !o.empty {
		t.Errorf("inside the repo: got %q (%s), want allow", o.kind, o.reason)
	}
	if o := call("codex", "Edit", f.repo); !o.empty {
		t.Errorf("codex: got %q (%s), want allow", o.kind, o.reason)
	}
	// an unreadable transcript cannot record that the instructions were shown, so a deny would repeat forever
	missing := map[string]any{"cwd": f.repo, "tool_name": "Edit", "transcript_path": filepath.Join(t.TempDir(), "gone.jsonl"),
		"tool_input": map[string]any{"file_path": other + "/sub/x.txt"}}
	if o := runPreHook(t, "claude", missing, "load-repo-instructions"); o.kind != "" || !strings.Contains(o.context, "other rules") {
		t.Errorf("unreadable transcript: got %q (%s), want context with the repo's AGENTS.md", o.kind, o.reason)
	}
	// the user-level ~/.claude/CLAUDE.md loads in every session, so files under ~/.claude get nothing
	userDir := filepath.Join(f.home, ".claude")
	for p, s := range map[string]string{userDir + "/CLAUDE.md": "global\n", userDir + "/projects/p/memory/m.md": "m\n"} {
		writeFile(t, p, s)
	}
	in := map[string]any{"cwd": f.repo, "tool_name": "Edit", "transcript_path": transcript,
		"tool_input": map[string]any{"file_path": userDir + "/projects/p/memory/m.md"}}
	if o := runPreHook(t, "claude", in, "load-repo-instructions"); !o.empty {
		t.Errorf("memory file under ~/.claude: got %q (%s), want allow", o.kind, o.reason)
	}
	writeFile(t, transcript, `{"content":"Project instructions from `+inst+`:"}`)
	if o := call("claude", "Edit", f.repo); !o.empty {
		t.Errorf("shown already: got %q (%s), want allow", o.kind, o.reason)
	}
}

// in a subagent, transcript_path is the main session's transcript, and the subagent's own is in its subagents folder.
// a marker counts as shown only in the transcript of the agent making the call
func TestSubagentTranscript(t *testing.T) {
	f := newFixture(t)
	t.Setenv("HOME", f.home)
	other, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	inst := filepath.Join(other, "AGENTS.md")
	dir := t.TempDir()
	main, sub := dir+"/session.jsonl", dir+"/session/subagents/agent-a1b2.jsonl"
	for p, s := range map[string]string{inst: "other rules\n", other + "/x.txt": "x\n"} {
		writeFile(t, p, s)
	}
	markers := `{"content":"Project instructions from ` + inst + `: ` + durableMarker + `: later"}`
	call := func(id, tool, file, check string) outcome {
		in := map[string]any{"cwd": f.repo, "tool_name": tool, "transcript_path": main, "agent_id": id,
			"agent_type": "general-purpose", "tool_input": map[string]any{"file_path": file, "content": "x"}}
		return runPreHook(t, "claude", in, check)
	}
	note := f.repo + "/.eric/notes/2026-01-01-x.md"
	for _, c := range []struct{ name, mainText, subText string }{
		{"shown in the subagent", "{}\n", markers},
		{"shown only in the main session", markers, "{}\n"},
	} {
		writeFile(t, main, c.mainText)
		writeFile(t, sub, c.subText)
		shown := c.subText == markers
		// the docs show agent_id both bare and with the agent- prefix its file name carries
		for _, id := range []string{"a1b2", "agent-a1b2"} {
			if o := call(id, "Edit", other+"/x.txt", "load-repo-instructions"); o.empty != shown {
				t.Errorf("%s, %s: Edit got %q (%s), want allow %v", c.name, id, o.kind, o.reason, shown)
			}
			if o := call(id, "Write", note, "note-durable-write"); o.empty != shown {
				t.Errorf("%s, %s: durable Write got %q (%s), want nothing %v", c.name, id, o.kind, o.context, shown)
			}
		}
	}
}

// the first write into memory, notes, or a handoff gets a sourcing note, once per session
func TestDurableWriteNote(t *testing.T) {
	f := newFixture(t)
	transcript := filepath.Join(t.TempDir(), "session.jsonl")
	writeFile(t, transcript, "{}\n")
	call := func(harness, file string) outcome {
		in := map[string]any{"cwd": f.repo, "tool_name": "Write", "transcript_path": transcript,
			"tool_input": map[string]any{"file_path": file, "content": "x"}}
		return runPreHook(t, harness, in, "note-durable-write")
	}
	for _, p := range []string{f.repo + "/.eric/notes/2026-01-01-x.md", f.repo + "/.eric/handoffs/2026-01-01-x.md",
		f.home + "/.claude/projects/p/memory/m.md"} {
		if o := call("claude", p); o.kind != "" || !strings.Contains(o.context, durableMarker) {
			t.Errorf("%s: got %q (%s), want the sourcing note", p, o.kind, o.context)
		}
	}
	for _, p := range []string{f.repo + "/src/main.go", f.repo + "/.eric/scratch/2026-01-01-x/a.txt"} {
		if o := call("claude", p); !o.empty {
			t.Errorf("%s: got %q (%s), want nothing", p, o.kind, o.context)
		}
	}
	if o := call("codex", f.repo+"/.eric/notes/2026-01-01-x.md"); !o.empty {
		t.Errorf("codex: got %q, want nothing", o.kind)
	}
	writeFile(t, transcript, `{"content":"`+durableMarker+`: later"}`)
	if o := call("claude", f.repo+"/.eric/notes/2026-01-01-x.md"); !o.empty {
		t.Errorf("shown already: got %q, want nothing", o.kind)
	}
}
