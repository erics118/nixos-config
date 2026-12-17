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

type commentStyle int

const (
	noComments    commentStyle = iota
	slashComments              // // lines and /* blocks */
	blockComments              // /* blocks */ only
	hashComments               // # lines
	dashComments               // -- lines
)

var styleOf = func() map[string]commentStyle {
	m := map[string]commentStyle{}
	for style, exts := range map[commentStyle]string{
		slashComments: ".c .cc .cpp .cxx .h .hpp .hh .js .jsx .ts .tsx .go .rs .java .kt .swift .cs .scala .php .json .jsonc .json5",
		blockComments: ".css .scss .less",
		hashComments:  ".sh .bash .zsh .py .nix .yaml .yml .toml .rb .pl",
		dashComments:  ".lua",
	} {
		for ext := range strings.FieldsSeq(exts) {
			m[ext] = style
		}
	}
	return m
}()

// flag the longest comment block over 3 lines in the text this call wrote: an Edit's new strings, or a Write's whole
// content. a header that opens the file is left out, and blocks an Edit left alone stay quiet
func warnCommentBlock(h *hook) string {
	f := h.str("file_path")
	style := styleOf[filepath.Ext(f)]
	if style == noComments || !workspace.IsFile(f) {
		return ""
	}
	// only the text this tool call wrote. pi's edits are separate places, so a blank line keeps their comments apart
	added := strings.Join(h.added(), "\n\n")
	file, err := os.ReadFile(f)
	if added == "" || err != nil {
		return ""
	}
	lines := strings.Split(added, "\n")
	// a block that opens the file is a header (license, userscript metadata), not an essay
	atTop := strings.SplitN(string(file), "\n", 2)[0] == lines[0]
	longest, end := longestComment(lines, style, atTop)
	if longest < 4 {
		return ""
	}
	loc := locate(f, string(file), lines[end-longest+1:end+1])
	return fmt.Sprintf("comment block of %d lines ending at %s. The user's instructions allow one to three lines. "+
		"Cut facts until it fits, or delete it. Never join lines into longer ones to fit.\n", longest, loc)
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
