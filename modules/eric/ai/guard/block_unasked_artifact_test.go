package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// a publish goes through only when the user's latest typed message asks for an artifact or a Claude Doc
func TestUnaskedArtifact(t *testing.T) {
	line := func(v map[string]any) string {
		b, _ := json.Marshal(v)
		return string(b)
	}
	typed := func(text string) string {
		return line(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": text}})
	}
	queued := func(text string) string {
		return line(map[string]any{"type": "attachment", "attachment": map[string]any{
			"type": "queued_command", "prompt": text, "origin": map[string]any{"kind": "human"}}})
	}
	meta := func(text string) string {
		return line(map[string]any{"type": "user", "isMeta": true, "message": map[string]any{"role": "user", "content": text}})
	}
	toolResult := line(map[string]any{"type": "user", "message": map[string]any{"role": "user",
		"content": []any{map[string]any{"type": "tool_result", "content": "published an artifact"}}}})
	assistant := line(map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant",
		"content": []any{map[string]any{"type": "text", "text": "I'll make an artifact"}}}})

	cases := []struct {
		name  string
		lines []string
		want  string
	}{
		{"asked by name", []string{typed("summarize it"), typed("make this an artifact")}, ""},
		{"publish asked", []string{typed("publish the page")}, ""},
		{"claude doc asked", []string{typed("put it in a Claude Doc")}, ""},
		{"not asked", []string{typed("make a study guide")}, "deny"},
		{"asked earlier only", []string{typed("make an artifact"), typed("now fix the math")}, "deny"},
		{"negated", []string{typed("don't make an artifact, just answer")}, "deny"},
		{"never", []string{typed("never publish anything")}, "deny"},
		{"queued ask is the latest", []string{typed("fix the math"), queued("actually publish it as an artifact")}, ""},
		{"meta text ignored", []string{typed("fix the math"), meta("tools: publish_version makes an artifact")}, "deny"},
		{"tool result ignored", []string{typed("fix the math"), toolResult}, "deny"},
		{"assistant text ignored", []string{typed("fix the math"), assistant}, "deny"},
		{"interrupt marker ignored", []string{typed("make an artifact"), typed("[Request interrupted by user]")}, ""},
	}
	for _, c := range cases {
		dir := t.TempDir()
		transcript := filepath.Join(dir, "s.jsonl")
		if err := os.WriteFile(transcript, []byte(strings.Join(c.lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		in := map[string]any{"cwd": dir, "tool_name": "mcp__claude-artifacts__publish_version", "transcript_path": transcript,
			"tool_input": map[string]any{"content": "<!DOCTYPE html>"}}
		o := runPreHook(t, "claude", in, "block-unasked-artifact")
		if c.want == "" && !o.empty {
			t.Errorf("%s: got %q (%s), want allow", c.name, o.kind, o.reason)
		}
		if c.want == "deny" && (o.kind != "deny" || !strings.Contains(o.reason, "do not retry")) {
			t.Errorf("%s: got %q (%s), want deny that says not to retry", c.name, o.kind, o.reason)
		}
	}

	// a subagent reads the main session's transcript, where the user's words are
	dir := t.TempDir()
	main := filepath.Join(dir, "s.jsonl")
	if err := os.WriteFile(main, []byte(typed("make an artifact")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sub := map[string]any{"cwd": dir, "tool_name": "mcp__claude_ai_Claude_Docs__batch", "transcript_path": main,
		"agent_id": "abc", "tool_input": map[string]any{}}
	if o := runPreHook(t, "claude", sub, "block-unasked-artifact"); !o.empty {
		t.Errorf("subagent: got %q (%s), want allow from the main transcript", o.kind, o.reason)
	}

	// an unreadable transcript cannot show an ask
	gone := map[string]any{"cwd": dir, "tool_name": "mcp__claude-artifacts__publish_files",
		"transcript_path": filepath.Join(dir, "gone.jsonl"), "tool_input": map[string]any{}}
	if o := runPreHook(t, "claude", gone, "block-unasked-artifact"); o.kind != "deny" {
		t.Errorf("unreadable transcript: got %q (%s), want deny", o.kind, o.reason)
	}
}
