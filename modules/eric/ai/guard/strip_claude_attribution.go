package main

import (
	"regexp"
	"strings"
)

// a trailer goes from its keyword, after any indent or robot emoji, to the end of its line or quote.
// Co-Authored-By may follow a message on its line, and the others start one
const trailerLead = `(?i)[ \t]*(\x{1F916}[ \t]*)?`

var (
	attribution = regexp.MustCompile(`(?i)(co-authored-by|assisted-by):.*(claude|anthropic)|generated with.*claude|claude-session:`)
	trailers    = []*regexp.Regexp{
		regexp.MustCompile(trailerLead + `(co-authored-by|assisted-by):[^\n"']*(claude|anthropic)[^\n"']*\n?`),
		regexp.MustCompile(`(?m)^` + trailerLead + `generated with[^\n"']*claude[^\n"']*\n?`),
		regexp.MustCompile(`(?m)^` + trailerLead + `claude-session:[^\n"']*\n?`),
	}
)

// strip claude attribution trailers from the messages of git commit commands before they run.
// the system prompt hardcodes Co-Authored-By and settings do not reliably remove it (anthropics/claude-code#4287, #7543)
func stripClaudeAttribution(h *hook) decision {
	if !h.anyCall(isCommit) || !attribution.MatchString(h.command) {
		return decision{}
	}
	s := h.command
	spans := h.commitMessages()
	for i := len(spans) - 1; i >= 0; i-- {
		lo, hi := spans[i][0], spans[i][1]
		msg := s[lo:hi]
		for _, re := range trailers {
			msg = re.ReplaceAllString(msg, "")
		}
		s = s[:lo] + msg + s[hi:]
	}
	if s == h.command {
		return decision{}
	}
	s = strings.TrimRight(s, "\n")
	return decision{command: &s}
}
