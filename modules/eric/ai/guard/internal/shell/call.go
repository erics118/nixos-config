package shell

import (
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"agent-guard/internal/cli"
)

// Program is the command's name, without its directory or a nix run flake prefix
func (c Call) Program() string { return program(At(c.Argv, 0)) }

func program(w string) string {
	t := Base(w)
	return t[strings.LastIndex(t, "#")+1:]
}

func (c Call) Args() []string {
	if len(c.Argv) == 0 {
		return nil
	}
	return c.Argv[1:]
}

// Parsed is the call's words read by its own program's options
func (c Call) Parsed() Args { return ParseArgs(c.Program(), c.Args()) }

var fdNumber = regexp.MustCompile(`^([0-9]+|-)$`)

// the redirects that write their word. >& writes it unless it names a descriptor
var writeRedirs = []syntax.RedirOperator{syntax.RdrOut, syntax.AppOut, syntax.RdrClob, syntax.AppClob, syntax.RdrAll,
	syntax.RdrAllClob, syntax.AppAll, syntax.AppAllClob, syntax.RdrInOut}

// Streams lists the files a redirect or tee writes
func (c Call) Streams() []string {
	var out []string
	for _, t := range c.streams() {
		out = append(out, t.Word)
	}
	return out
}

// streams is where the call's output goes: its write redirects, which carry alt (the empty-var world),
// and tee's file operands, which do not
func (c Call) streams() []Target {
	var out []Target
	for _, r := range c.Redirs {
		if slices.Contains(writeRedirs, r.Op) || (r.Op == syntax.DplOut && !fdNumber.MatchString(r.Word)) {
			out = append(out, Target{Word: r.Word, Alt: r.Alt})
		}
	}
	if c.Program() == "tee" {
		for _, w := range c.Parsed().Operands {
			out = append(out, Target{Word: w})
		}
	}
	return out
}

// a Target is a path a call writes
type Target struct {
	// Word is the path as written
	Word string
	// Alt is a redirect target's empty-var (cd-failed) rendering, checked alongside word; "" when there is none
	Alt string
	// Into lists the sources a copy writes into word under their own names, when word is a folder
	Into []string
	// Folder marks a word the call always treats as a folder, as cp -t does
	Folder bool
	// Creates marks a new file or folder, as mkdir or touch makes, rather than an overwrite
	Creates bool
}

var copiers = []string{"cp", "mv", "install", "rsync", "ln"}

// Targets lists the paths the call writes: redirects and tee, the destination of cp, mv, install, rsync, or ln,
// dd's of=, the output option of sort, tree, uniq, or git diff and log, the files an in-place sed or perl or truncate
// changes, the files an awk, sed, or interpreter script writes, and what mkdir, touch, install -d, or git worktree add creates
func (c Call) Targets() []Target {
	out := c.streams()
	add := func(creates bool, words ...string) {
		for _, w := range words {
			out = append(out, Target{Word: w, Creates: creates})
		}
	}
	p := c.Parsed()
	switch t := c.Program(); {
	case c.inPlaceEdit():
		add(false, c.inPlaceFiles()...)
	case t == "truncate":
		add(false, p.Operands...)
	case t == "mkdir" || t == "touch" || (t == "install" && p.Has("-d", "--directory")):
		add(true, p.Operands...)
	case slices.Contains(copiers, t):
		// rsync's -t keeps times, so only the others name a target folder with it
		if dir, ok := p.Value("-t", "--target-directory"); ok && t != "rsync" {
			out = append(out, Target{Word: dir, Into: p.Operands, Folder: true})
		} else if t == "ln" && len(p.Operands) == 1 {
			out = append(out, Target{Word: ".", Into: p.Operands, Folder: true})
		} else if len(p.Operands) > 1 {
			out = append(out, Target{Word: p.Operands[len(p.Operands)-1], Into: p.Operands[:len(p.Operands)-1]})
		}
	case t == "dd":
		for _, a := range c.Args() {
			if f, ok := strings.CutPrefix(a, "of="); ok {
				add(false, f)
			}
		}
	case t == "sort" || t == "tree":
		if f, ok := p.Value("-o", "--output"); ok {
			add(false, f)
		}
	case t == "uniq" && len(p.Operands) > 1:
		add(false, p.Operands[1])
	case t == "awk" || t == "sed":
		add(false, programWrites(c).files...)
	case Interpreter(t) != "":
		add(false, scriptWrites(c.ScriptText())...)
	}
	if r, ok := c.Git(); ok && r.Is("git", "worktree", "add") == cli.Yes {
		add(true, At(r.Operands, 0))
	} else if f, m := GitOutput(r); ok && m.Possible() {
		add(false, f)
	}
	return out
}

// GitOutput is the file a git diff, log, show, or whatchanged writes with --output, and whether it may write one
func GitOutput(r cli.Result) (string, cli.Match) {
	if !slices.Contains([]string{"diff", "log", "show", "whatchanged"}, At(GitSub(r), 0)) {
		return "", cli.No
	}
	return r.Value("--output")
}

// interpreters run a script given as a word, which can write files the shell never names
var interpreters = regexp.MustCompile(`^(python(3(\.[0-9]+)?)?|node|ruby|perl)$`)

// ScriptText is the words a call passes, unquoted, and the here-string or heredoc it reads,
// so a script given as python3 -c "open(\"f\", \"w\")" reads without its escapes
func (c Call) ScriptText() string {
	parts := slices.Clone(c.Argv)
	if s, ok := c.hereText(); ok {
		parts = append(parts, s)
	}
	return strings.Join(parts, "\n")
}

// WritesFiles reports a script with a write call in python, node, ruby, or perl
func WritesFiles(c Call) bool { return LineMatch(scriptWrite, c.ScriptText()) }

// inPlaceEdit reports sed or perl editing its files in place
func (c Call) inPlaceEdit() bool {
	t := c.Program()
	return (t == "sed" || t == "perl") && c.Parsed().Has("-i", "--in-place")
}

// inPlaceFiles is what an in-place sed or perl edits: its operands, past the script,
// which -e or -f names or which sed otherwise takes as its first operand
func (c Call) inPlaceFiles() []string {
	p := c.Parsed()
	files := p.Operands
	if c.Program() == "sed" && !p.Has("-e", "-f", "--expression", "--file") && len(files) > 0 {
		files = files[1:]
	}
	return files
}

// awkSedText is the awk or sed program text: what -e gives, else the first operand. a program from a file with -f
// is not read, as no script file is
func (c Call) awkSedText() string {
	p := c.Parsed()
	if e, ok := p.Value("-e", "--expression"); ok {
		return e
	}
	if p.Has("-f", "--file") {
		return ""
	}
	return At(p.Operands, 0)
}

var (
	// awk's print and printf write to a file after > or >>, and run a command after | or |&
	awkOutput = regexp.MustCompile(`\bprintf?\b[^;{}\n]*?(>>|>|\|&|\|)\s*("([^"]*)"|[^\s;}]+)`)
	awkRuns   = regexp.MustCompile(`\bsystem\s*\(|\|\s*getline`)
	// an awk string literal, so its contents can be masked before the output and run regexes read the program
	awkStr = regexp.MustCompile(`"(?:\\.|[^"\\])*"`)
	// an awk regex literal: a /.../ where an expression starts, so a / after a value reads as division
	awkRegex = regexp.MustCompile(`(?:^|[~(,{;!&|])\s*/(?:\\.|[^/\\\n])*/`)
	// sed's w and W commands and the w flag of s write the file named to the end of the line, and e runs a command
	sedWrite = regexp.MustCompile(`(?m)(?:^|[;{}])\s*(?:[0-9$]+|/[^/]*/)?\s*[wW]\s+([^;}\n]+)|s/(?:\\.|[^\\/])*/(?:\\.|[^\\/])*/[gpiImM0-9]*w\s*([^;}\n]+)`)
	sedRuns  = regexp.MustCompile(`(?m)(?:^|[;{}])\s*(?:[0-9$]+|/[^/]*/)?\s*e(\s|;|$)|s/(?:\\.|[^\\/])*/(?:\\.|[^\\/])*/[gpiImM0-9]*e`)
)

// a programWrite is what an awk or sed program writes. runs marks one that runs a command or writes to a file
// it names by an expression, which the guard cannot see
type programWrite struct {
	files []string
	runs  bool
}

func programWrites(c Call) programWrite {
	text := c.awkSedText()
	var w programWrite
	switch c.Program() {
	case "awk":
		text = maskAwkStrings(text)
		w.runs = awkRuns.MatchString(text)
		for _, m := range awkOutput.FindAllStringSubmatch(text, -1) {
			if strings.HasPrefix(m[1], "|") || !strings.HasPrefix(m[2], `"`) {
				w.runs = true
			} else {
				w.files = append(w.files, m[3])
			}
		}
	case "sed":
		w.runs = sedRuns.MatchString(text)
		for _, m := range sedWrite.FindAllStringSubmatch(text, -1) {
			w.files = append(w.files, strings.TrimSpace(m[1]+m[2]))
		}
	}
	return w
}

// maskAwkStrings blanks the characters the output and run regexes key on inside awk string and regex
// literals, so a >, |, or system( in a printf format or a /\|/ match is read as text while a real
// redirect to a quoted file still parses
func maskAwkStrings(text string) string {
	b := []byte(text)
	mask := func(from, to int) {
		for i := from; i < to; i++ {
			if strings.IndexByte(">|&;{}(", b[i]) >= 0 {
				b[i] = '_'
			}
		}
	}
	for _, span := range awkStr.FindAllStringIndex(text, -1) {
		mask(span[0]+1, span[1]-1)
	}
	// strings are masked first, so a / inside one cannot open a regex
	for _, span := range awkRegex.FindAllStringIndex(string(b), -1) {
		mask(span[0]+strings.IndexByte(string(b[span[0]:span[1]]), '/')+1, span[1]-1)
	}
	return string(b)
}

var (
	// a write call in python, node, ruby, or perl
	scriptWrite = regexp.MustCompile(`write_text|write_bytes|writeFileSync|appendFileSync|writeFile\b|createWriteStream|` +
		`File\.(write|open|new)|IO\.write|open\([^)]*['"][wa]\+?['"]|open\s*\(?[^,]*,\s*['"]\s*\+?>`)
	pathWrite    = regexp.MustCompile(`Path\(\s*['"]([^'"]+)['"]\s*\)\.write_(?:text|bytes)`)
	openWrite    = regexp.MustCompile(`open\(\s*['"]([^'"]+)['"]\s*,\s*['"][wa]`)
	nodeWrite    = regexp.MustCompile(`(?:writeFileSync|appendFileSync)\(\s*['"]([^'"]+)['"]`)
	singleQuoted = regexp.MustCompile(`'([^'\s]+)'`)
	doubleQuoted = regexp.MustCompile(`"([^"\s]+)"`)
)

// scriptWrites is the paths an interpreter script writes: the literal path each write names. when a write
// targets a variable instead, every quoted path the script names counts, so a write the guard cannot place still checks
func scriptWrites(text string) []string {
	if !LineMatch(scriptWrite, text) {
		return nil
	}
	var literal []string
	for _, re := range []*regexp.Regexp{pathWrite, openWrite, nodeWrite} {
		literal = append(literal, lineSubmatches(re, text)...)
	}
	paths := literal
	if len(literal) == 0 || len(literal) < len(scriptWrite.FindAllString(text, -1)) {
		paths = append(lineSubmatches(singleQuoted, text), lineSubmatches(doubleQuoted, text)...)
	}
	// perl opens with the mode in front of the path, as ">file"
	for i, p := range paths {
		paths[i] = strings.TrimLeft(p, "+<> ")
	}
	return paths
}

// Dirs is where the call may run: its dir when known, else what a branch could have left. empty when unknown
func (c Call) Dirs() []string {
	if c.Dir != "" {
		return []string{c.Dir}
	}
	return c.Maybe
}
