package main

import (
	"bytes"
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"strings"
)

// the tools that make or change a claude.ai artifact or Claude Doc
var artifactTools = []string{
	"mcp__claude-artifacts__publish_version", "mcp__claude-artifacts__publish_files",
	"mcp__claude-artifacts__edit_version", "mcp__claude-artifacts__create_from_type",
	"mcp__claude-artifacts__copy_file", "mcp__claude-artifacts__copy_asset", "mcp__claude-artifacts__upload_asset",
	"mcp__claude_ai_Claude_Docs__create", "mcp__claude_ai_Claude_Docs__batch", "mcp__claude_ai_Claude_Docs__update",
}

var (
	artifactAsk     = regexp.MustCompile(`(?i)\b(artifacts?|publish\w*|claude docs?)\b`)
	artifactRefusal = regexp.MustCompile(`(?i)\b(don'?t|do not|never|no|stop|without)\b[^.!?\n]{0,30}\b(artifacts?|publish\w*|claude docs?)\b`)
)

// typed text that is not the user's: harness notices, skill bodies, summaries, interrupt markers
var notTyped = []string{"<system-reminder", "<task-notification", "<local-command", "Another Claude session",
	"Base directory for this skill", "This session is being continued", "Caveat:", "[Request interrupted"}

// the artifact servers publish on their own initiative. the user wants one only when they say so,
// so a publish goes through only when the user's latest typed message names an artifact, a Claude Doc, or publishing.
// a deny, not an ask: an ask prompt stalls the turn until the user answers
func blockUnaskedArtifact(h *hook) decision {
	if h.harness != harnessClaude {
		return decision{}
	}
	msg, ok := latestTyped(mainTranscript(h.transcript))
	if ok && artifactAsk.MatchString(msg) && !artifactRefusal.MatchString(msg) {
		return decision{}
	}
	return deny("Not published: the user's latest message does not ask for a Claude artifact or Claude Doc. " +
		"Give the content in chat or in a local file instead, do not retry, and do not ask whether to publish. " +
		"The user names an artifact when they want one.")
}

// in a subagent, hook.go points at the subagent's own transcript, but the user's words are in the main one
func mainTranscript(p string) string {
	if before, _, found := strings.Cut(p, "/subagents/"); found {
		return before + ".jsonl"
	}
	return p
}

// latestTyped returns the last message the user typed, including one queued mid-turn
func latestTyped(path string) (string, bool) {
	data, err := os.ReadFile(path)
	if err != nil || path == "" {
		return "", false
	}
	var last string
	found := false
	for _, raw := range bytes.Split(data, []byte("\n")) {
		var l struct {
			Type    string
			IsMeta  bool
			Message struct {
				Content json.RawMessage
			}
			Attachment struct {
				Type   string
				Prompt string
				Origin struct{ Kind string }
			}
		}
		if json.Unmarshal(raw, &l) != nil {
			continue
		}
		text := ""
		switch {
		case l.Type == "attachment" && l.Attachment.Type == "queued_command" && l.Attachment.Origin.Kind == "human":
			text = l.Attachment.Prompt
		case l.Type == "user" && !l.IsMeta:
			text = userText(l.Message.Content)
		}
		if text == "" || slices.ContainsFunc(notTyped, func(p string) bool { return strings.HasPrefix(text, p) }) {
			continue
		}
		last, found = text, true
	}
	return last, found
}

// userText is a user entry's typed text: the string, or its text parts. tool results are not typed
func userText(c json.RawMessage) string {
	var s string
	if json.Unmarshal(c, &s) == nil {
		return s
	}
	var parts []struct{ Type, Text string }
	_ = json.Unmarshal(c, &parts)
	var b strings.Builder
	for _, p := range parts {
		if p.Type == "text" {
			b.WriteString(p.Text)
		}
	}
	return b.String()
}
