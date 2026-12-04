package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"agent-guard/internal/workspace"
)

var (
	hashBang    = regexp.MustCompile(`^[[:space:]]*#!`)
	hashComment = regexp.MustCompile(`^[[:space:]]*#`)
	dashComment = regexp.MustCompile(`^[[:space:]]*--`)
	slashLine   = regexp.MustCompile(`^[[:space:]]*//`)
	blockOpen   = regexp.MustCompile(`^[[:space:]]*/\*`)
	shebangLine = regexp.MustCompile(`^#!`)
)

// commentStyle is how a language writes comments
type commentStyle int

const (
	noComments    commentStyle = iota
	slashComments              // // lines and /* blocks */
	blockComments              // /* blocks */ only
	hashComments               // # lines
	dashComments               // -- lines
)

// styleOf is the comment style of each file extension the check reads
var styleOf = func() map[string]commentStyle {
	m := map[string]commentStyle{}
	for style, exts := range map[commentStyle]string{
		slashComments: ".c .cc .cpp .cxx .h .hpp .hh .js .jsx .ts .tsx .go .rs .java .kt .swift .cs .scala .php .json .jsonc .json5",
		blockComments: ".css .scss .less",
		hashComments:  ".sh .bash .zsh .py .nix .yaml .yml .toml .rb .pl",
		dashComments:  ".lua",
	} {
		for _, ext := range strings.Fields(exts) {
			m[ext] = style
		}
	}
	return m
}()

// flag comment blocks longer than 3 lines in the text an edit introduced.
// scans only newly written text, so pre-existing blocks in an edited file stay quiet
func warnCommentBlock(h *hook) (string, int) {
	f := h.str("file_path")
	style := styleOf[filepath.Ext(f)]
	if style == noComments || !workspace.IsFile(f) {
		return "", 0
	}
	// only the text this tool call wrote. pi's edits are separate places, so a blank line keeps their comments apart
	added := strings.Join(h.edit().added(), "\n\n")
	file, err := os.ReadFile(f)
	if added == "" || err != nil {
		return "", 0
	}
	lines := strings.Split(added, "\n")
	// a block that opens the file is a header (license, userscript metadata), not an essay
	atTop := strings.SplitN(string(file), "\n", 2)[0] == lines[0]
	longest, end := longestComment(lines, style, atTop)
	if longest < 4 {
		return "", 0
	}
	loc := locate(f, string(file), lines[end-longest+1:end+1])
	return fmt.Sprintf("comment block of %d lines ending at %s. AGENTS.md: one line is best, two or three max, never a rationale/essay block. cut it to the durable fact or delete it.\n", longest, loc), 2
}

// longestComment is the length of the longest run of comment lines and the index of its last line,
// leaving out a header at the top of the file
func longestComment(lines []string, style commentStyle, atTop bool) (longest, end int) {
	streak, inBlock, header := 0, false, false
	for i, line := range lines {
		c := false
		switch style {
		case hashComments:
			c = !hashBang.MatchString(line) && hashComment.MatchString(line)
		case dashComments:
			c = dashComment.MatchString(line)
		default:
			switch {
			case inBlock:
				c = true
				inBlock = !strings.Contains(line, "*/")
			case style == slashComments && slashLine.MatchString(line):
				c = true
			case blockOpen.MatchString(line):
				c = true
				inBlock = !strings.Contains(line, "*/")
			}
		}
		if c && streak == 0 {
			header = atTop && (i == 0 || (i == 1 && shebangLine.MatchString(lines[0])))
		}
		if !c {
			streak = 0
			continue
		}
		streak++
		if !header && streak > longest {
			longest, end = streak, i
		}
	}
	return longest, end
}

// locate is f with the line the added block ends on in the file, or f alone when the block is not found
func locate(f, file string, block []string) string {
	fileLines := strings.Split(file, "\n")
	for i := range fileLines {
		if i+len(block) <= len(fileLines) && slices.Equal(fileLines[i:i+len(block)], block) {
			return fmt.Sprintf("%s:%d", f, i+len(block))
		}
	}
	return f
}
