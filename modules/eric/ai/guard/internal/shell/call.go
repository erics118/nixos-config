package shell

import (
	"fmt"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"agent-guard/internal/cli"
)

// Program is the command's name, without its directory or a nix run flake prefix, lowercased where the filesystem
// finds a program under any case: a path anywhere, and a bare name on macOS
func (c Call) Program() string { return program(At(c.Argv, 0)) }

func program(w string) string {
	t := exactName(w)
	if strings.Contains(w, "/") || runtime.GOOS == "darwin" {
		t = strings.ToLower(t)
	}
	return t
}

// exactName is the name as written, which a shell builtin or function must match, since zsh looks those up by case
func exactName(w string) string {
	t := Base(w)
	return t[strings.LastIndex(t, "#")+1:]
}

func (c Call) Args() []string {
	if len(c.Argv) == 0 {
		return nil
	}
	return c.Argv[1:]
}

func (c Call) Parsed() cli.Result { return ParseArgs(c.Program(), c.Args()) }

var fdNumber = regexp.MustCompile(`^([0-9]+|-)$`)

// the redirects that write their word. >& writes it unless it names a descriptor
var writeRedirs = []syntax.RedirOperator{syntax.RdrOut, syntax.AppOut, syntax.RdrClob, syntax.AppClob, syntax.RdrAll,
	syntax.RdrAllClob, syntax.AppAll, syntax.AppAllClob, syntax.RdrInOut}

func (c Call) Streams() []string {
	var out []string
	for _, t := range c.streams() {
		out = append(out, t.Word)
	}
	return out
}

// write redirects carry alts, and tee's file operands do not
func (c Call) streams() []Target {
	var out []Target
	for _, r := range c.Redirs {
		if slices.Contains(writeRedirs, r.Op) || (r.Op == syntax.DplOut && !fdNumber.MatchString(r.Word)) {
			out = append(out, Target{Word: r.Word, Alts: r.Alts, SafeName: r.SafeName})
		}
	}
	if c.Program() == "tee" {
		for _, w := range c.Parsed().Operands {
			out = append(out, Target{Word: w})
		}
	}
	return out
}

type Target struct {
	Word string
	// Alts is a redirect's Redir.Alts, checked alongside word, and nil for every other target
	Alts []string
	// SafeName is a redirect's Redir.SafeName, and false for every other target
	SafeName bool
	// Into lists the sources a copy writes into word under their own names, when word is a folder
	Into []string
	// Folder marks a word the call always treats as a folder, as cp -t does
	Folder bool
	// Creates marks a new file or folder, as mkdir or touch makes, rather than an overwrite
	Creates bool
}

var copiers = []string{"cp", "mv", "install", "rsync", "ln"}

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
		// sed -i still runs the program, whose w commands write their own files
		if t == "sed" {
			add(false, programWrites(c).files...)
		}
	case t == "truncate":
		add(false, p.Operands...)
	case t == "mkdir" || t == "touch" || (t == "install" && p.Has("-d", "--directory") == cli.Yes):
		add(true, p.Operands...)
	case slices.Contains(copiers, t):
		// rsync's -t keeps times, so only the others name a target folder with it
		dir, m := "", cli.No
		if t != "rsync" {
			dir, m = value(p, "-t", "--target-directory")
		}
		// an option that may be -t in a form the guard cannot read, such as --target, may take any word as the folder
		if m == cli.Maybe {
			out = append(out, Target{Word: Unknown})
		} else if m == cli.Yes {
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
		if f, m := value(p, "-o", "--output"); m == cli.Yes {
			add(false, f)
		} else if m == cli.Maybe {
			add(false, Unknown)
		}
	case t == "uniq" && len(p.Operands) > 1:
		add(false, p.Operands[1])
	case t == "find":
		args := c.Args()
		for i, a := range args {
			if slices.Contains([]string{"-fprint", "-fprint0", "-fprintf", "-fls"}, a) {
				add(false, At(args, i+1))
			}
		}
	case t == "awk" || t == "sed":
		add(false, programWrites(c).files...)
	case Interpreter(t) != "":
		add(false, scriptWrites(c.openedArgs(c.ScriptText()))...)
	}
	if r, ok := c.Git(); ok && r.Is("git", "worktree", "add") == cli.Yes {
		add(true, At(r.Operands, 0))
	} else if f, m := GitOutput(r); ok && m.Possible() {
		add(false, f)
	}
	return out
}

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

// openedArgs puts each known word a python script is given in place of the sys.argv[n] it opens, and a value no path
// check can place for the match fd gives it
func (c Call) openedArgs(text string) string {
	fromFd := slices.ContainsFunc(c.prefix, func(w string) bool { return program(w) == "fd" })
	lead := LeadingArgs(Interpreter(c.Program()), c.Args())
	args := lead.Operands
	if lead.Has("-c") == cli.Yes {
		args = slices.Concat([]string{"-c"}, args)
	}
	for i, w := range args {
		// Unknown holds a ), which would end the open( early
		if fromFd && w == Unknown {
			w = "$match"
		} else if strings.Contains(w, "$") {
			continue
		}
		for _, end := range []string{")", ","} {
			text = strings.ReplaceAll(text, fmt.Sprintf("open(sys.argv[%d]%s", i, end), "open("+strconv.Quote(w)+end)
		}
	}
	return text
}

func WritesFiles(c Call) bool { return LineMatch(scriptWrite, c.ScriptText()) }

func (c Call) inPlaceEdit() bool {
	t := c.Program()
	return (t == "sed" || t == "perl") && c.Parsed().Has("-i", "--in-place").Possible()
}

// sed takes its script as the first operand unless -e or -f names it
func (c Call) inPlaceFiles() []string {
	p := c.Parsed()
	files := p.Operands
	if c.Program() == "sed" && p.Has("-e", "-f", "--expression", "--file") == cli.No && len(files) > 0 {
		files = files[1:]
	}
	return files
}

// SedChanges reports a sed call that may write a file or run a command, or whose program the guard cannot read.
// --sandbox makes sed itself refuse e, r, and w, but not -i
func SedChanges(c Call) bool {
	p := c.Parsed()
	if c.inPlaceEdit() {
		return true
	}
	if p.Has("--sandbox") == cli.Yes {
		return false
	}
	w := programWrites(c)
	return w.runs || len(w.files) > 0 || p.Has("-f", "--file").Possible()
}

// awkSedText is the program, each -e in turn, and false when an option the guard cannot read, such as a prefix of
// --expression, may give it. a program from a file with -f is not read, as no script file is
func (c Call) awkSedText() (string, bool) {
	p := c.Parsed()
	expr := []string{"-e", "--expression"}
	if _, m := value(p, expr...); m == cli.Maybe {
		return "", false
	} else if m == cli.Yes {
		return strings.Join(p.Values(expr...), "\n"), true
	}
	if p.Has("-f", "--file") == cli.Yes {
		return "", true
	}
	return At(p.Operands, 0), true
}

var (
	// awk's print and printf write to a file after > or >>, and run a command after | or |&
	awkOutput = regexp.MustCompile(`\bprintf?\b[^;{}\n]*?(>>|>|\|&|\|)\s*("([^"]*)"|[^\s;}]+)`)
	awkRuns   = regexp.MustCompile(`\bsystem\s*\(|\|\s*getline`)
	// an awk string literal, so its contents can be masked before the output and run regexes read the program
	awkStr = regexp.MustCompile(`"(?:\\.|[^"\\])*"`)
	// an awk regex literal: a /.../ where an expression starts, so a / after a value reads as division
	awkRegex = regexp.MustCompile(`(?:^|[~(,{;!&|])\s*/(?:\\.|[^/\\\n])*/`)
)

// sedEffects reads a sed program command by command, past each address, and returns the files its w and W commands
// and s's w flag write, to the end of the line. runs reports an e command or s flag, an r or R, which read a file
// the guard does not follow, or anything it cannot read, such as an unknown command or an unclosed regex
func sedEffects(text string) (files []string, runs bool) {
	i := 0
	eol := func() string {
		j := strings.IndexByte(text[i:], '\n')
		if j < 0 {
			j = len(text) - i
		}
		s := text[i : i+j]
		i += j
		return s
	}
	// delimited skips a part that ends at d, past escapes, and reports whether it closed
	delimited := func(d byte) bool {
		for ; i < len(text); i++ {
			switch text[i] {
			case '\\':
				i++
			case d:
				i++
				return true
			}
		}
		return false
	}
	spaces := func() {
		for i < len(text) && (text[i] == ' ' || text[i] == '\t') {
			i++
		}
	}
	address := func() bool {
		switch {
		case i < len(text) && text[i] == '/':
			i++
			if !delimited('/') {
				return false
			}
		case i+1 < len(text) && text[i] == '\\':
			d := text[i+1]
			i += 2
			if !delimited(d) {
				return false
			}
		default:
			for i < len(text) && strings.IndexByte("0123456789$+~", text[i]) >= 0 {
				i++
			}
			return true
		}
		for i < len(text) && (text[i] == 'I' || text[i] == 'M') {
			i++
		}
		return true
	}
	for i < len(text) {
		if c := text[i]; strings.IndexByte(" \t\n;{}", c) >= 0 {
			i++
			continue
		} else if c == '#' {
			eol()
			continue
		}
		if !address() {
			return files, true
		}
		spaces()
		if i < len(text) && text[i] == ',' {
			i++
			spaces()
			if !address() {
				return files, true
			}
		}
		spaces()
		for i < len(text) && (text[i] == '!' || text[i] == ' ') {
			i++
		}
		if i >= len(text) {
			break
		}
		cmd := text[i]
		i++
		switch cmd {
		case '{', '}', ';', '\n', 'd', 'D', 'g', 'G', 'h', 'H', 'n', 'N', 'p', 'P', 'x', '=', 'z', 'F', 'q', 'Q', 'l', 'L':
			for i < len(text) && text[i] >= '0' && text[i] <= '9' {
				i++
			}
		case 'a', 'i', 'c':
			// the text runs to the end of the line, and on past each line that ends in a backslash
			for line := eol(); strings.HasSuffix(line, `\`) && i < len(text); line = eol() {
				i++
			}
		case 'b', 't', 'T', ':', 'v':
			for i < len(text) && text[i] != ';' && text[i] != '\n' {
				i++
			}
		case 'w', 'W':
			spaces()
			files = append(files, strings.TrimSpace(eol()))
		case 'y', 's':
			if i >= len(text) || text[i] == '\\' || text[i] == '\n' {
				return files, true
			}
			d := text[i]
			i++
			// the pattern, then the replacement or the target letters
			for range 2 {
				if !delimited(d) {
					return files, true
				}
			}
			if cmd == 'y' {
				continue
			}
			for i < len(text) && strings.IndexByte("gpiImM0123456789", text[i]) >= 0 {
				i++
			}
			switch {
			case i < len(text) && text[i] == 'e':
				return files, true
			case i < len(text) && text[i] == 'w':
				i++
				spaces()
				files = append(files, strings.TrimSpace(eol()))
			case i < len(text) && strings.IndexByte(" \t\n;}", text[i]) < 0:
				return files, true
			}
		default:
			return files, true
		}
	}
	return files, false
}

// a programWrite is what an awk or sed program writes. runs marks one that runs a command or writes to a file
// it names by an expression, which the guard cannot see
type programWrite struct {
	files []string
	runs  bool
}

func programWrites(c Call) programWrite {
	text, known := c.awkSedText()
	text = strings.ReplaceAll(text, unknownNumber, "1")
	w := programWrite{runs: !known}
	switch c.Program() {
	case "awk":
		// gawk's -e, --source, -i, and -l bring in code the guard cannot read, so only these options are safe
		for _, o := range c.Parsed().Opts {
			if !o.Is("-F", "-v", "-f", "--field-separator", "--assign", "--file") {
				w.runs = true
				return w
			}
		}
		text = maskAwkStrings(text)
		w.runs = w.runs || awkRuns.MatchString(text)
		for _, m := range awkOutput.FindAllStringSubmatch(maskAwkParens(text), -1) {
			if strings.HasPrefix(m[1], "|") || !strings.HasPrefix(m[2], `"`) {
				w.runs = true
			} else {
				w.files = append(w.files, m[3])
			}
		}
	case "sed":
		files, runs := sedEffects(text)
		w.files, w.runs = files, w.runs || runs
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

// innermost parentheses closed within one statement, so a stray ( hides no later redirect
var awkParens = regexp.MustCompile(`\([^()\n;{}]*\)`)

// maskAwkParens blanks each > inside parentheses, which compares, from the innermost pair out.
// a comma ends the word print, and still shows a file named by an expression in parentheses as one.
// each level is a pass over the text, and a > nested past the last one still reads as a redirect
func maskAwkParens(text string) string {
	blank := strings.NewReplacer("(", ",", ")", ",", ">", ",")
	for range 16 {
		text = awkParens.ReplaceAllStringFunc(text, blank.Replace)
	}
	return text
}

var (
	// a write call in python, node, ruby, or perl
	scriptWrite = regexp.MustCompile(`write_text|write_bytes|writeFileSync|appendFileSync|writeFile\b|createWriteStream|` +
		`File\.(write|open|new)|IO\.write|open\([^)]*['"][wa]\+?['"]|open\s*\(?[^,]*,\s*['"]\s*\+?>`)
	pathWrite = regexp.MustCompile(`Path\(\s*['"]([^'"]+)['"]\s*\)\.write_(?:text|bytes)`)
	openWrite = regexp.MustCompile(`open\(\s*['"]([^'"]+)['"]\s*,\s*['"][wa]`)
	nodeWrite = regexp.MustCompile(`(?:writeFileSync|appendFileSync)\(\s*['"]([^'"]+)['"]`)
	// a python read of a path named in place, which no write can reach unless the script names the path again
	pathRead = regexp.MustCompile(`\bopen\(\s*(?:os\.path\.expanduser\(\s*['"][^'"]+['"]\s*\)|['"][^'"]+['"])\s*` +
		`(?:,\s*(?:(?:mode\s*=\s*)?['"]r[bt]?['"]|(?:encoding|errors|newline|buffering)\s*=\s*(?:['"][^'"]*['"]|\w+))\s*)*\)|` +
		`\bPath\(\s*['"][^'"]+['"]\s*\)\.read_(?:text|bytes)`)
	singleQuoted = regexp.MustCompile(`'([^'\s]+)'`)
	doubleQuoted = regexp.MustCompile(`"([^"\s]+)"`)
)

// scriptWrites is the paths an interpreter script writes: the literal path each write names. when a write
// targets a variable instead, every quoted path the script names counts, except in a pathRead, so a write the guard
// cannot place still checks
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
		text = pathRead.ReplaceAllString(text, "")
		paths = append(lineSubmatches(singleQuoted, text), lineSubmatches(doubleQuoted, text)...)
	}
	// perl opens with the mode in front of the path, as ">file"
	for i, p := range paths {
		paths[i] = strings.TrimLeft(p, "+<> ")
	}
	return paths
}
