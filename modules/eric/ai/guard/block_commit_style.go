package main

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"agent-guard/internal/shell"
)

// limits that fit nearly all of the user's own commits from before agents wrote most of them
const (
	maxCommitTitle = 50
	maxCommitBody  = 5
	maxCommitLine  = 72
)

const commitStyleMsg = `The user's commits are one short lowercase line, like "fix sketchybar" or "tweak wezterm padding". ` +
	`Most have nothing under it. A commit with several changes may list them, one short lowercase fragment per line. ` +
	`%s. Pass the message with -m, and put the reasoning in your reply, not in the commit.`

var (
	// the message inside "$(cat <<'EOF' ... EOF)", a common way to pass one
	catHeredoc = regexp.MustCompile(`(?s)\$\(\s*cat <<-?\s*\\?['"]?(\w+)['"]?\n(.*)`)
	// a conventional commit prefix, fix: or feat(scope):
	commitPrefix = regexp.MustCompile(`^\w+(\([^)]*\))?!?: `)
	// the first line of a message git writes itself, for a merge, a revert, or a squash
	gitTitle = regexp.MustCompile(`^(Merge (branch|remote-tracking branch|tag|commit|pull request) |(Revert|Reapply) "|Squashed commit of the following:$)`)
)

// gitMessageFile reports a file git writes a message into, for a merge or a squash
func gitMessageFile(path string) bool {
	base := filepath.Base(path)
	return base == "MERGE_MSG" || base == "SQUASH_MSG"
}

// hold agent commit messages to the user's style: a short lowercase title, and at most a short list under it.
// claude's own trailers do not count, since strip-claude-attribution removes them
func blockCommitStyle(h *hook) decision {
	for _, c := range h.calls {
		if !isCommit(c) {
			continue
		}
		r, _ := c.Git()
		var lines []string
		gitWritten := false
		for _, o := range shell.SubOpts(r) {
			switch {
			case o.Is("-F", "--file") && len(o.Values) > 0 && gitMessageFile(o.Values[0]):
				gitWritten = true
			case o.Is("-m", "--message") && len(o.Values) > 0:
				msg := o.Values[0]
				// the value of a substitution is not known, so read its heredoc from the command
				if c.Spans != nil {
					if m := catHeredoc.FindStringSubmatch(h.command[c.Spans[o.Last][0]:c.Spans[o.Last][1]]); m != nil {
						msg = heredocBody(m[2], m[1])
					}
				}
				lines = append(lines, messageLines(msg)...)
			case o.Is("-F", "--file") && !slices.Equal(o.Values, []string{"-"}):
				return deny(fmt.Sprintf(commitStyleMsg, "The guard cannot read a message from a file, so pass it with -m"))
			case o.Is("-F", "--file"):
				for _, rd := range c.Redirs {
					if rd.HdocSpan != nil {
						lines = append(lines, messageLines(heredocBody(h.command[rd.HdocSpan[0]:rd.HdocSpan[1]], rd.Word))...)
					}
				}
			}
		}
		if gitWritten || len(lines) == 0 || gitTitle.MatchString(lines[0]) {
			continue
		}
		title, body := lines[0], lines[1:]
		n := utf8.RuneCountInString(commitPrefix.ReplaceAllString(title, ""))
		problem := ""
		switch {
		case n > maxCommitTitle:
			problem = fmt.Sprintf("This title is %d characters, and the most is %d", n, maxCommitTitle)
		case startsSentence(title):
			problem = "This title starts with a capital"
		case slices.ContainsFunc(body, func(l string) bool { return startsSentence(l) || strings.HasSuffix(l, ".") }):
			problem = "This one has sentences under the title"
		case slices.ContainsFunc(body, func(l string) bool { return utf8.RuneCountInString(l) > maxCommitLine }):
			problem = "This one has a long line under the title"
		case len(body) > maxCommitBody:
			problem = fmt.Sprintf("This one has %d lines under the title, and the most is %d", len(body), maxCommitBody)
		}
		if problem != "" {
			return deny(fmt.Sprintf(commitStyleMsg, problem))
		}
	}
	return decision{}
}

// startsSentence reports a line whose first word is capitalized. a name in capitals, such as README, is not
func startsSentence(line string) bool {
	r := []rune(strings.TrimLeft(line, "-* "))
	return len(r) > 1 && unicode.IsUpper(r[0]) && unicode.IsLower(r[1])
}

// heredocBody is a heredoc's text up to the line that starts with its closing word
func heredocBody(s, word string) string {
	body, _, _ := strings.Cut("\n"+s, "\n"+word)
	return body
}

// messageLines is a message's lines with text, without claude's trailers
func messageLines(msg string) []string {
	for _, re := range trailers {
		msg = re.ReplaceAllString(msg, "")
	}
	var out []string
	for l := range strings.Lines(msg) {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}
