package main

import (
	"bytes"
	"io"
	"slices"
	"strings"
	"testing"
)

func decide(t *testing.T, harness string, checks ...string) string {
	t.Helper()
	return runPreHook(t, harness, map[string]any{"tool_input": map[string]any{"command": "ls"}}, checks...).kind
}

// claude sends Agent for a subagent, and the Claude in Chrome tools by their MCP names
var knownTools = []string{"Agent", "Bash", "Edit", "Monitor", "Read", "Write", "mcp__claude-artifacts__copy_asset",
	"mcp__claude-artifacts__copy_file", "mcp__claude-artifacts__create_from_type", "mcp__claude-artifacts__edit_version",
	"mcp__claude-artifacts__publish_files", "mcp__claude-artifacts__publish_version", "mcp__claude-artifacts__upload_asset",
	"mcp__claude-in-chrome__browser_batch", "mcp__claude-in-chrome__navigate", "mcp__claude_ai_Claude_Docs__batch",
	"mcp__claude_ai_Claude_Docs__create", "mcp__claude_ai_Claude_Docs__update"}

func TestPanickingCheckDenies(t *testing.T) {
	saved := preChecks
	defer func() { preChecks = saved }()
	preChecks = append(slices.Clone(saved), preCheck{meta{"test-panic", shellTools}, func(*hook) decision { panic("boom") }})
	if got := decide(t, "claude", "test-panic"); got != "deny" {
		t.Fatalf("got %q, want deny", got)
	}
}

// a rewritten command is what runs, so the checks judge it again
func TestRewrittenCommandIsChecked(t *testing.T) {
	saved := preChecks
	defer func() { preChecks = saved }()
	rm := "rm x"
	preChecks = append(slices.Clone(saved), preCheck{meta{"test-rewrite", shellTools}, func(*hook) decision { return decision{command: &rm} }})
	if got := decide(t, "claude", "test-rewrite", "block-rm"); got != "deny" {
		t.Fatalf("got %q, want deny", got)
	}
}

// an ask from the re-check keeps the rewrite, which is still what runs
func TestAskOnRewriteKeepsIt(t *testing.T) {
	saved := preChecks
	defer func() { preChecks = saved }()
	rewritten := "echo rewritten"
	preChecks = append(slices.Clone(saved),
		preCheck{meta{"test-rewrite", shellTools}, func(h *hook) decision {
			if h.command == "ls" {
				return decision{command: &rewritten}
			}
			return decision{}
		}},
		preCheck{meta{"test-ask", shellTools}, func(h *hook) decision {
			if h.command == rewritten {
				return ask("asks")
			}
			return decision{}
		}})
	o := runPreHook(t, "claude", map[string]any{"tool_input": map[string]any{"command": "ls"}}, "test-rewrite", "test-ask")
	if o.kind != "ask" || o.command == nil || *o.command != rewritten {
		t.Fatalf("got %q with %v, want ask with the rewrite", o.kind, o.command)
	}
}

// the re-check of a rewrite reads only the rewritten command, even an empty one, which is not parsed
func TestRewriteStartsClean(t *testing.T) {
	saved := preChecks
	defer func() { preChecks = saved }()
	empty := ""
	var second *hook
	preChecks = append(slices.Clone(saved), preCheck{meta{"test-empty", shellTools}, func(h *hook) decision {
		if h.command == "" {
			second = h
			return decision{}
		}
		h.written()
		return decision{command: &empty}
	}})
	decide(t, "claude", "test-empty")
	if second == nil || len(second.calls) > 0 || len(second.programs) > 0 || second.writes != nil {
		t.Fatalf("the re-check kept state from the first command: %+v", second)
	}
}

func TestUnknownCheckDenies(t *testing.T) {
	if got := decide(t, "claude", "no-such-check"); got != "deny" {
		t.Fatalf("got %q, want deny", got)
	}
}

// test.sh compares this list with the hook matchers
func TestToolsCommand(t *testing.T) {
	pre := strings.Join(knownTools, "\n") + "\n"
	for event, want := range map[string]string{"pre": pre, "post": "Edit\nWrite\n"} {
		var out bytes.Buffer
		if code := run([]string{"tools", event}, strings.NewReader(""), &out, io.Discard); code != 0 || out.String() != want {
			t.Errorf("tools %s: exit %d, got %q, want %q", event, code, out.String(), want)
		}
	}
}

// a mistyped harness would otherwise run as claude, so under codex an ask would not become a deny
func TestUnknownHarnessDenies(t *testing.T) {
	if got := decide(t, "codx"); got != "deny" {
		t.Fatalf("got %q, want deny", got)
	}
}

func TestCheckTable(t *testing.T) {
	seen := map[string]bool{}
	var all []meta
	for _, c := range preChecks {
		all = append(all, c.meta)
	}
	for _, c := range postChecks {
		all = append(all, c.meta)
	}
	for _, m := range all {
		if seen[m.name] {
			t.Errorf("two checks are named %s", m.name)
		}
		seen[m.name] = true
		if len(m.tools) == 0 {
			t.Errorf("no tool runs %s", m.name)
		}
		for _, tool := range m.tools {
			if !slices.Contains(knownTools, tool) {
				t.Errorf("%s runs on %s, which no harness sends", m.name, tool)
			}
		}
	}
}

func TestBadEventDenies(t *testing.T) {
	var out bytes.Buffer
	run([]string{"pre", "claude"}, strings.NewReader("not json"), &out, io.Discard)
	if !strings.Contains(out.String(), `"deny"`) {
		t.Fatalf("got %q, want a deny", out.String())
	}
	// a post hook cannot block a call that already ran, so it reports with a nonzero exit
	if code := run([]string{"post", "claude"}, strings.NewReader("not json"), io.Discard, io.Discard); code == 0 {
		t.Fatal("post hook exited 0 on a bad event")
	}
}

// an event that is valid JSON but lacks what its tool must send is not checkable, so it denies too
func TestMalformedEventDenies(t *testing.T) {
	pre := func(event string) string {
		var out bytes.Buffer
		run([]string{"pre", "claude"}, strings.NewReader(event), &out, io.Discard)
		return out.String()
	}
	for _, event := range []string{`{}`, `{"tool_name":"Bash"}`, `{"tool_name":"Bash","tool_input":{"command":7}}`,
		`{"tool_name":"Bash","tool_input":null}`, `{"tool_name":"Monitor","tool_input":{}}`, `{"tool_name":"Read","tool_input":{}}`,
		`{"tool_name":"Edit","tool_input":{"file_path":3}}`} {
		if got := pre(event); !strings.Contains(got, `"deny"`) {
			t.Errorf("%s: got %q, want a deny", event, got)
		}
	}
	// Monitor's ws form watches a socket and runs no command, and a tool no check reads has nothing to send
	for _, event := range []string{`{"tool_name":"Monitor","tool_input":{"ws":{"url":"wss://x"}}}`, `{"tool_name":"Grep","tool_input":{}}`,
		`{"tool_name":"Bash","tool_input":{"command":"ls"}}`} {
		if got := pre(event); strings.Contains(got, `"deny"`) {
			t.Errorf("%s: got %q, want no deny", event, got)
		}
	}
	if code := run([]string{"post", "claude"}, strings.NewReader(`{"tool_name":"Write","tool_input":{}}`), io.Discard, io.Discard); code == 0 {
		t.Error("post hook exited 0 on a Write with no file_path")
	}
}
