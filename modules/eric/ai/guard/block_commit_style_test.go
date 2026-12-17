package main

import (
	"strings"
	"testing"
)

func TestCommitStyle(t *testing.T) {
	f := newFixture(t)
	run := func(cmd string, checks ...string) outcome {
		in := map[string]any{"cwd": f.repo, "tool_name": "Bash", "tool_input": map[string]any{"command": cmd}}
		return runPreHook(t, "claude", in, checks...)
	}
	long := strings.Repeat("a", 51)
	for _, cmd := range []string{
		"git commit -m 'fix sketchybar'",
		"git commit -qm 'update README'",
		"git commit --message='tweak wezterm padding'",
		"git commit -m '" + long[1:] + "'",
		"git commit -m 'fix(spotify-player): " + long[1:] + "'",
		"git commit -q -F - <<'EOF'\nfix sketchybar\nEOF",
		"git commit -m \"$(cat <<'EOF'\nfix sketchybar\nEOF\n)\"",
		"git commit -m 'fix sketchybar\n\nCo-Authored-By: Claude <noreply@anthropic.com>'",
		"git commit -m 'fix sketchybar\n\nfix weather icons being mono\nadd missing weather icons\nbetter mode logic'",
		"git commit -m 'misc' -m '- README typos\n- VLESS port'",
		"git commit -q -F - <<'EOF'\nfix sketchybar\n\n- one\nEOF",
		"git commit --amend --no-edit",
		"git merge --no-edit topic",
		"rg -n 'git commit -m' notes.md",
		// messages git writes itself
		"git commit -F .git/MERGE_MSG",
		"git commit -q --file=\"$(git rev-parse --git-dir)/SQUASH_MSG\"",
		"git commit -m \"Merge branch 'topic' into main\"",
		"git commit -m \"Merge remote-tracking branch 'origin/main'\"",
		"git commit -m 'Revert \"fix sketchybar\"' -m 'This reverts commit 0123abc.'",
		"git commit -q -F - <<'EOF'\nSquashed commit of the following:\n\ncommit 0123abc\nAuthor: Eric\nEOF",
	} {
		if o := run(cmd, "block-commit-style"); !o.empty {
			t.Errorf("%q: got %q (%s), want allow", cmd, o.kind, o.reason)
		}
	}
	for cmd, why := range map[string]string{
		"git commit -m 'fix nvim config for neovim 0.13\n\nThe 0.13 type stubs reject plain values'":   "sentences",
		"git commit -m 'fix sketchybar' -m 'the icons were mono because of a font change.'":            "sentences",
		"git commit -m 'fix sketchybar' -m 'a\nb\nc\nd\ne\nf'":                                         "6 lines",
		"git commit -m \"$(cat <<'EOF'\nfix sketchybar\n\n- " + strings.Repeat("b", 73) + "\nEOF\n)\"": "long line",
		"git commit -m '" + long + "'":                                  "51 characters",
		"git commit -m 'fix(spotify-player): " + long + "'":             "51 characters",
		"git commit -m 'Fix sketchybar'":                                "capital",
		"git commit -m 'Merge the two wezterm configs'":                 "capital",
		"git commit -m 'Revert to the old padding'":                     "capital",
		"git commit -F notes/msg.txt":                                   "-m",
		"git commit -F msg.txt":                                         "-m",
		"git add -A && git commit -q -m 'Fix sketchybar' && git log -1": "capital",
	} {
		if o := run(cmd, "block-commit-style"); o.kind != "deny" || !strings.Contains(o.reason, why) {
			t.Errorf("%q: got %q (%s), want a denial that says %q", cmd, o.kind, o.reason, why)
		}
	}
	// a message that breaks the style is sent back before the user is asked to approve the commit
	f.git(".", "config", "eric-agent.commit", "ask")
	if o := run("git commit -m 'Fix it'", "block-agent-commit", "block-commit-style"); o.kind != "deny" {
		t.Errorf("ask mode: got %q (%s), want the style denial first", o.kind, o.reason)
	}
}
