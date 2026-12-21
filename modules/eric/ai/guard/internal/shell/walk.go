package shell

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/expand"
	"mvdan.cc/sh/v3/syntax"

	"agent-guard/internal/workspace"
)

// nested scripts and function calls are followed this many levels deep. deeper ones deny
const maxDepth = 16

// loops walk their bodies twice, so the walk denies past this many statements instead of growing exponentially
const maxSteps = 10000

// a loop over at most this many literal words is walked once for each. past it, the loop variable is unknown
const maxLoopValues = 16

type shellVar struct {
	value string
	known bool
	// either marks a var that holds value (when known) on some paths and alt (when altKnown) on others, such as one
	// set only after cd x &&, or from ${y:-v}. a call that reads it is walked once for each, and a redirect target
	// is checked under both
	either   bool
	alt      string
	altKnown bool
	exported bool
	// slashFree marks a loop variable over plain words with no /, glob, or .., whose value is unknown but never
	// moves a file name out of its folder
	slashFree bool
}

type state struct {
	Loc
	piped bool
	pipe  int
	// after is the ids of the calls && joins to this point, which all succeeded to reach it
	after []int
	// prev is the directory before the last cd, for cd -
	prev  string
	stack []string
	// stackLost marks a pushd stack a branch may have changed
	stackLost bool
	cdpath    []string
	vars      map[string]shellVar
	funcs     map[string]*syntax.Stmt
	// shadowed names a command the command redefined through zsh's functions or aliases arrays or the alias builtin,
	// whose code the walk does not see. shadowAll marks a redefinition under a name it cannot tell
	shadowed  map[string]bool
	shadowAll bool
	// ifs marks a changed IFS, which splits an unquoted expansion where the walk does not
	ifs bool
	// pins fixes each expansion of the call being walked to one of the values it may hold
	pins map[*syntax.ParamExp]shellVar
}

func newState(dir string) *state {
	return &state{Loc: Loc{Dir: dir}, vars: map[string]shellVar{}, funcs: map[string]*syntax.Stmt{}, shadowed: map[string]bool{}}
}

func (s *state) clone() *state {
	c := *s
	c.Loc = s.Loc.clone()
	c.after = slices.Clone(s.after)
	c.stack = slices.Clone(s.stack)
	c.cdpath = slices.Clone(s.cdpath)
	c.vars = maps.Clone(s.vars)
	c.funcs = maps.Clone(s.funcs)
	c.shadowed = maps.Clone(s.shadowed)
	c.pins = maps.Clone(s.pins)
	return &c
}

// forget marks each variable named as set to a value the walk cannot see
func (s *state) forget(names ...string) {
	for _, n := range names {
		s.vars[n] = shellVar{exported: s.vars[n].exported}
	}
}

func (s *state) child(loc Loc) *state {
	c := newState("")
	c.Loc = loc.clone()
	for k, v := range s.vars {
		if v.exported {
			c.vars[k] = v
		}
	}
	if s.vars["CDPATH"].exported {
		c.cdpath = slices.Clone(s.cdpath)
	}
	return c
}

// merge folds in a branch that may or may not run, so whatever it changed becomes unknown
func (s *state) merge(branch *state) {
	if s.Dir == "" || branch.Dir != s.Dir || branch.MayBeHome != s.MayBeHome {
		maybe := slices.Concat(s.Dirs(), branch.Dirs())
		slices.Sort(maybe)
		s.Dir, s.Maybe = "", slices.Compact(maybe)
		s.Moved = s.Moved || branch.Moved
		s.MayBeHome = s.MayBeHome || branch.MayBeHome
	}
	if branch.movedBy != s.movedBy {
		s.movedBy = unsureMove
	}
	if branch.prev != s.prev {
		s.prev = ""
	}
	if s.stackLost = s.stackLost || branch.stackLost || !slices.Equal(s.stack, branch.stack); s.stackLost {
		s.stack = nil
	}
	s.cdpath = slices.Compact(slices.Sorted(slices.Values(slices.Concat(s.cdpath, branch.cdpath))))
	for k, v := range branch.vars {
		// a var only the branch set, even to an unknown value, no longer reads from the guard's environment
		if old, set := s.vars[k]; !set || old != v {
			s.vars[k] = joined(k, old, set, v)
		}
	}
	for k, v := range s.vars {
		if _, ok := branch.vars[k]; !ok {
			s.vars[k] = shellVar{exported: v.exported}
		}
	}
	maps.Copy(s.funcs, branch.funcs)
	maps.Copy(s.shadowed, branch.shadowed)
	s.shadowAll = s.shadowAll || branch.shadowAll
	s.ifs = s.ifs || branch.ifs
}

// joined is k after a branch that may have set it to v, where it held old, or was unset when set is false.
// a known literal over one value is either of the two
func joined(k string, old shellVar, set bool, v shellVar) shellVar {
	switch {
	case !v.known || v.either:
	case set && old.mayHold(v.value):
		old.exported = v.exported
		return old
	case !set:
		return shellVar{value: v.value, known: true, either: true, alt: os.Getenv(k), altKnown: true, exported: v.exported}
	case !old.either:
		return shellVar{value: v.value, known: true, either: true, alt: old.value, altKnown: old.known, exported: v.exported}
	}
	return shellVar{exported: v.exported}
}

// mayHold reports a var that holds x on some path
func (v shellVar) mayHold(x string) bool {
	return (v.known && v.value == x) || (v.either && v.altKnown && v.alt == x)
}

// scratch reports a var that is a fresh scratch folder or empty. an empty one only makes a write fail
func (v shellVar) scratch() bool {
	return v.either && v.known && v.altKnown && v.alt == "" && filepath.Base(v.value) == ScratchMark
}

func (s *state) setDir(d string) {
	s.prev = s.Dir
	s.moveTo(d)
	// a cd clears it even to an unknown dir: a relative cd from $HOME, such as cd sub, no longer searches all of it
	s.MayBeHome = false
}

func (s *state) cdTo(p string) {
	bases := s.Dirs()
	if len(bases) == 0 {
		bases = []string{""}
	}
	if !strings.HasPrefix(p, "/") && !strings.HasPrefix(p, ".") && !strings.HasPrefix(p, "~") {
		bases = append(bases, s.cdpath...)
	}
	var to []string
	for _, d := range bases {
		r := ResolveIn(d, p)
		switch {
		case r == "":
		case globChars.MatchString(r):
			matches, _ := filepath.Glob(r)
			to = append(to, matches...)
		default:
			to = append(to, r)
		}
	}
	if len(to) == 1 {
		s.setDir(to[0])
		return
	}
	s.setDir("")
	s.Maybe = to
}

// ResolveIn expands a leading ~, ~user, $HOME, or $PWD and joins a relative path onto dir.
// it returns "" when the result depends on something unknown
func ResolveIn(dir, p string) string {
	home := os.Getenv("HOME")
	switch {
	case p == "~" || strings.HasPrefix(p, "~/"):
		p = home + p[1:]
	case p == "~+" || strings.HasPrefix(p, "~+/"):
		if dir == "" {
			return ""
		}
		p = dir + p[2:]
	case strings.HasPrefix(p, "~-") || strings.HasPrefix(p, "~$"):
		return ""
	case strings.HasPrefix(p, "~"):
		// ~user is that user's home, a sibling of this one, unless zsh reads it as a variable holding a path
		user, rest, _ := strings.Cut(p[1:], "/")
		if strings.HasPrefix(os.Getenv(user), "/") {
			return ""
		}
		p = filepath.Join(filepath.Dir(home), user, rest)
	case strings.HasPrefix(p, "$HOME"):
		p = home + p[len("$HOME"):]
	case strings.HasPrefix(p, "$PWD"):
		if dir == "" {
			return ""
		}
		p = dir + p[len("$PWD"):]
	}
	// a variable the command never set, such as $TMPDIR, has the value the guard's own environment gives it
	known := !strings.Contains(p, Unknown)
	p = os.Expand(p, func(name string) string {
		v, ok := os.LookupEnv(name)
		known = known && ok && name != ""
		return v
	})
	if !known || strings.Contains(p, "$") {
		return ""
	}
	if strings.HasPrefix(p, "/") {
		return filepath.Clean(p)
	}
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, p)
}

var cdFlags = regexp.MustCompile(`^-[LPe@qs]+$`)

// apply runs a builtin's effect on the shell. zsh finds a builtin only by its exact name, and a path runs a program,
// which cannot move the shell. chdir is zsh's other name for cd
func (s *state) apply(c Call) {
	args := c.Args()
	name := At(c.Argv, 0)
	switch name {
	case "cd", "chdir", "pushd":
		s.movedBy = c.id
		i := 0
		for i < len(args) && cdFlags.MatchString(args[i]) {
			i++
		}
		if i < len(args) && args[i] == "--" {
			i++
		}
		top := s.Dir
		switch rest := args[i:]; {
		case len(rest) == 0 && name != "pushd":
			s.setDir(os.Getenv("HOME"))
		case len(rest) == 1 && rest[0] == "-" && name != "pushd":
			s.setDir(s.prev)
		case len(rest) != 1 || strings.HasPrefix(rest[0], "-") || strings.HasPrefix(rest[0], "+"):
			s.setDir("")
		case c.dyn[1+i]:
			s.setDir("")
			s.MayBeHome = true
		default:
			s.cdTo(rest[0])
		}
		if name == "pushd" {
			s.stack = append(s.stack, top)
		}
	case "popd":
		s.movedBy = c.id
		if n := len(s.stack); n > 0 && !s.stackLost {
			s.setDir(s.stack[n-1])
			s.stack = s.stack[:n-1]
		} else {
			s.setDir("")
		}
	case "unset":
		for _, a := range args {
			delete(s.vars, a)
		}
	// these set the variables they name to values the walk cannot see, and read and getopts set REPLY and OPTARG too
	case "read", "mapfile", "readarray", "getopts", "printf", "print", "vared", "zparseopts", "zstyle":
		for _, a := range args {
			if n, _, _ := strings.Cut(a, "?"); varName.MatchString(n) {
				s.forget(n)
			}
		}
		s.forget("REPLY", "reply", "OPTARG", "OPTIND")
	case "alias":
		for _, a := range args {
			if n, _, ok := strings.Cut(a, "="); ok {
				s.shadowed[n] = true
			}
		}
	}
}

var varName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func (s *state) assign(a *syntax.Assign, export bool) {
	if a.Name == nil {
		return
	}
	name := a.Name.Value
	old := s.vars[name]
	if a.Naked {
		if _, ok := s.vars[name]; ok || !export {
			old.exported = old.exported || export
			s.vars[name] = old
		}
		return
	}
	v := shellVar{exported: old.exported || export}
	if !a.Append && a.Index == nil && a.Array == nil {
		v.value, v.known = s.literal(a.Value)
		if !v.known {
			if e, ok := s.eitherWord(a.Value); ok {
				e.exported = v.exported
				v = e
			}
		}
	}
	s.vars[name] = v
	switch name {
	case "IFS":
		s.ifs = true
	// zsh's functions and aliases arrays define a function or alias by name
	case "functions", "aliases", "galiases", "dis_functions", "dis_aliases":
		key, known := "", false
		if w, ok := a.Index.(*syntax.Word); ok {
			key, known = s.literal(w)
		}
		if known && key != "" {
			s.shadowed[key] = true
		} else {
			s.shadowAll = true
		}
	case "cdpath":
		s.cdpath = nil
		if a.Array != nil {
			for _, e := range a.Array.Elems {
				s.cdpath = append(s.cdpath, s.word(e.Value))
			}
		}
	case "CDPATH":
		s.cdpath = strings.Split(v.value, ":")
	}
}

type walker struct {
	calls   []Call
	visited map[*syntax.CallExpr]bool
	// missed counts the calls only the fallback reached
	missed int
	steps  int
	pipes  int
	// ids counts the calls walked, whose number each call keeps as its id
	ids int
	// repeats is how many loop values the statement being walked is walked for
	repeats int
	// spans marks a walk of the agent's own command, whose top-level calls keep their words' positions
	spans bool
}

// parseCalls walks the agent's command, keeping where each top-level word sits in it
func parseCalls(src, cwd string) ([]Call, error) { return walk(src, cwd, true) }

// parseScript walks shell code from elsewhere, such as a git alias body, whose positions name nothing in the command
func parseScript(src, cwd string) ([]Call, error) { return walk(src, cwd, false) }

func walk(src, cwd string, spans bool) ([]Call, error) {
	w := walker{visited: map[*syntax.CallExpr]bool{}, spans: spans}
	err := w.file(src, newState(cwd), 0)
	return w.calls, err
}

func (w *walker) file(src string, st *state, depth int) error {
	if depth > maxDepth {
		return fmt.Errorf("scripts nest more than %d levels deep", maxDepth)
	}
	f, err := parse(src)
	if err != nil {
		if depth > 0 {
			return fmt.Errorf("%v in the nested script: %s", err, src)
		}
		return err
	}
	if err := w.stmts(f.Stmts, st, depth); err != nil {
		return err
	}
	// a call the walk did not reach is still checked, from an unknown directory
	var missed []*syntax.Stmt
	syntax.Walk(f, func(n syntax.Node) bool {
		if s, ok := n.(*syntax.Stmt); ok {
			if ce, ok := s.Cmd.(*syntax.CallExpr); ok && !w.visited[ce] {
				missed = append(missed, s)
			}
		}
		return true
	})
	for _, s := range missed {
		if ce := s.Cmd.(*syntax.CallExpr); !w.visited[ce] {
			w.missed++
			if err := w.call(ce, s.Redirs, newState(""), depth); err != nil {
				return err
			}
		}
	}
	return nil
}

func (w *walker) stmts(list []*syntax.Stmt, st *state, depth int) error {
	for _, s := range list {
		if err := w.stmt(s, st, depth); err != nil {
			return err
		}
	}
	return nil
}

func (w *walker) stmt(s *syntax.Stmt, st *state, depth int) error {
	if w.steps++; w.steps > maxSteps {
		return fmt.Errorf("the command has more than %d statements to walk", maxSteps)
	}
	// a background job runs in a subshell
	if s.Background || s.Coprocess || s.Disown {
		st = st.clone()
	}
	if _, ok := s.Cmd.(*syntax.CallExpr); !ok {
		// a compound command's redirects, or a bare one that zsh runs as cat, still write
		if len(s.Redirs) > 0 {
			w.calls = append(w.calls, st.newCall(s.Redirs, false))
		}
		for _, r := range s.Redirs {
			if err := w.inner(r, st, depth); err != nil {
				return err
			}
		}
	}
	switch c := s.Cmd.(type) {
	case nil:
		return nil
	case *syntax.CallExpr:
		return w.call(c, s.Redirs, st, depth)
	case *syntax.BinaryCmd:
		return w.binary(c, st, depth)
	case *syntax.Subshell:
		return w.stmts(c.Stmts, st.clone(), depth)
	case *syntax.Block:
		return w.stmts(c.Stmts, st, depth)
	case *syntax.IfClause:
		return w.ifClause(c, st, depth)
	case *syntax.CaseClause:
		return w.caseClause(c, st, depth)
	case *syntax.WhileClause:
		return w.loop(c, st, depth, func(in *state) error {
			if err := w.stmts(c.Cond, in, depth); err != nil {
				return err
			}
			return w.stmts(c.Do, in, depth)
		})
	case *syntax.ForClause:
		return w.forClause(c, st, depth)
	case *syntax.DeclClause:
		return w.declare(c, st, depth)
	case *syntax.FuncDecl:
		if c.Name != nil {
			st.funcs[c.Name.Value] = c.Body
		}
		// a definition runs nothing, so its body is walked here only to collect it
		return w.stmt(c.Body, st.clone(), depth)
	}
	// a test, arithmetic, time, or coproc may change state the walk does not model
	branch := st.clone()
	err := w.inner(s.Cmd, branch, depth)
	st.merge(branch)
	// [[ =~ ]] sets the match variables
	if _, ok := s.Cmd.(*syntax.TestClause); ok {
		st.forget("MATCH", "match", "MBEGIN", "MEND", "mbegin", "mend", "BASH_REMATCH")
	}
	return err
}

func (w *walker) binary(c *syntax.BinaryCmd, st *state, depth int) error {
	switch c.Op {
	case syntax.AndStmt:
		// the first part always runs. each later part runs only when the ones before it succeed,
		// so it sees their cds, but after the chain they may not hold
		in := st
		for i, p := range andChain(c) {
			id := w.ids + 1
			if err := w.stmt(p, in, depth); err != nil {
				return err
			}
			if i == 0 {
				in = st.clone()
			}
			if _, ok := p.Cmd.(*syntax.CallExpr); ok && !p.Negated {
				in.after = append(in.after, id)
			}
		}
		st.merge(in)
		return nil
	case syntax.OrStmt:
		if err := w.stmt(c.X, st, depth); err != nil {
			return err
		}
		y := st.clone()
		err := w.stmt(c.Y, y, depth)
		st.merge(y)
		return err
	}
	// bash runs every side of a pipe in a subshell, zsh keeps the last one in the shell
	x, y := st.clone(), st.clone()
	if st.pipe == 0 {
		x.pipe, y.pipe = w.newPipe(), w.pipes
	}
	if err := w.stmt(c.X, x, depth); err != nil {
		return err
	}
	y.piped = true
	err := w.stmt(c.Y, y, depth)
	st.merge(y)
	return err
}

// andChain flattens a && b && c, which parses as (a && b) && c
func andChain(c *syntax.BinaryCmd) []*syntax.Stmt {
	if x, ok := c.X.Cmd.(*syntax.BinaryCmd); ok && x.Op == syntax.AndStmt && plainStmt(c.X) {
		return append(andChain(x), c.Y)
	}
	return []*syntax.Stmt{c.X, c.Y}
}

func plainStmt(s *syntax.Stmt) bool {
	return !s.Negated && !s.Background && !s.Coprocess && !s.Disown && len(s.Redirs) == 0
}

func (w *walker) ifClause(c *syntax.IfClause, st *state, depth int) error {
	if err := w.stmts(c.Cond, st, depth); err != nil {
		return err
	}
	then := st.clone()
	if err := w.stmts(c.Then, then, depth); err != nil {
		return err
	}
	other := st.clone()
	if c.Else != nil {
		if err := w.ifClause(c.Else, other, depth); err != nil {
			return err
		}
	}
	st.merge(then)
	st.merge(other)
	return nil
}

// loop walks a body twice: once as the first pass sees the shell, and once as any later pass might, where every
// variable the loop assigns or the first pass changed may hold any value, since a third pass can carry it further
func (w *walker) loop(node syntax.Node, st *state, depth int, body func(*state) error) error {
	first := st.clone()
	if err := body(first); err != nil {
		return err
	}
	later := st.clone()
	later.merge(first)
	syntax.Walk(node, func(n syntax.Node) bool {
		if a, ok := n.(*syntax.Assign); ok && a.Name != nil {
			later.forget(a.Name.Value)
		}
		return true
	})
	for k, v := range first.vars {
		if st.vars[k] != v {
			later.forget(k)
		}
	}
	if err := body(later); err != nil {
		return err
	}
	st.merge(later)
	return nil
}

// inner walks the statements and substitutions directly inside node, with $(...) and <(...) in subshells
func (w *walker) inner(node syntax.Node, st *state, depth int) error {
	var err error
	syntax.Walk(node, func(n syntax.Node) bool {
		if err != nil {
			return false
		}
		switch n := n.(type) {
		case *syntax.Stmt:
			err = w.stmt(n, st, depth)
			return false
		case *syntax.CmdSubst:
			err = w.stmts(n.Stmts, st.clone(), depth)
			return false
		case *syntax.ProcSubst:
			// >(...) reads the output written to it, as the end of a pipe does
			sub := st.clone()
			if n.Op == syntax.CmdOut {
				sub.piped, sub.pipe = true, w.newPipe()
			}
			err = w.stmts(n.Stmts, sub, depth)
			return false
		// ${x:=v} and ${x=v} assign x a value the walk does not track
		case *syntax.ParamExp:
			if n.Param != nil && n.Exp != nil && strings.Contains(n.Exp.Op.String(), "=") {
				st.vars[n.Param.Value] = shellVar{exported: st.vars[n.Param.Value].exported}
			}
		}
		return true
	})
	return err
}

func (s *state) redirs(rs []*syntax.Redirect, top bool) []Redir {
	var out []Redir
	for _, r := range rs {
		word, alts := s.maybeWord(r.Word)
		rd := Redir{Op: r.Op, Word: word, Alts: alts, SafeName: s.safeName(r.Word)}
		if r.Hdoc != nil {
			h := s.word(r.Hdoc)
			rd.hdoc = &h
			if top {
				rd.HdocSpan = &[2]int{int(r.Hdoc.Pos().Offset()), int(r.Hdoc.End().Offset())}
			}
		}
		out = append(out, rd)
	}
	return out
}

func (w *walker) call(ce *syntax.CallExpr, rs []*syntax.Redirect, st *state, depth int) error {
	// the call runs under one of its worlds, so the shell after it is any of theirs
	if worlds := st.worlds(ce); worlds != nil {
		var out *state
		for _, world := range worlds {
			if err := w.call(ce, rs, world, depth); err != nil {
				return err
			}
			world.pins = st.pins
			if out == nil {
				out = world
			} else {
				out.merge(world)
			}
		}
		*st = *out
		return nil
	}
	w.visited[ce] = true
	top := w.spans && depth == 0
	c := st.newCall(rs, top)
	w.ids++
	c.id, c.after = w.ids, slices.Clone(st.after)
	c.Env = st.env(ce.Assigns)
	// the program is the first word that expands to something
	var name *syntax.Word
	for _, a := range ce.Args {
		words := st.fields(a)
		if name == nil && len(words) > 0 {
			name = a
		}
		c.Argv = append(c.Argv, words...)
		for range words {
			c.dyn = append(c.dyn, st.dynamic(a))
			if top {
				c.Spans = append(c.Spans, [2]int{int(a.Pos().Offset()), int(a.End().Offset())})
			}
		}
	}
	if name != nil {
		if why := st.opaque(name); why != "" {
			c.Hidden = hiddenName
			c.Detail = fmt.Sprintf("The unknown name is `%s`: %s.", written(name), why)
		}
	}
	if runsZshCode(ce) {
		c.Hidden = hiddenZsh
	}
	out := callsOf(c)
	if len(c.Argv) > 0 && (st.shadowAll || st.shadowed[At(c.Argv, 0)] || st.shadowed[At(out[len(out)-1].Argv, 0)]) {
		out[len(out)-1].Hidden = hiddenShadow
	}
	w.calls = append(w.calls, out...)
	for _, a := range ce.Assigns {
		if err := w.inner(a, st, depth); err != nil {
			return err
		}
	}
	for _, a := range ce.Args {
		if err := w.inner(a, st, depth); err != nil {
			return err
		}
	}
	for _, r := range rs {
		if err := w.inner(r, st, depth); err != nil {
			return err
		}
	}
	if len(c.Argv) == 0 {
		for _, a := range ce.Assigns {
			st.assign(a, false)
		}
		return w.shellCode(out, nil, st, depth)
	}
	// the last call is the command behind any wrapper, or find's last action
	real := out[len(out)-1]
	// a function call runs its body in this shell, where the definition left it, behind noglob or nocorrect too.
	// zsh finds it by its exact name
	precommand := func(w string) bool { return w == "noglob" || w == "nocorrect" }
	if body, ok := st.funcs[At(real.Argv, 0)]; ok && !slices.ContainsFunc(real.prefix, func(w string) bool { return !precommand(w) }) {
		return w.inlined(body, st, depth+1)
	}
	if err := w.shellCode(out, ce.Assigns, st, depth); err != nil {
		return err
	}
	if inShell(real) {
		st.apply(real)
	}
	return nil
}

// inShell reports a call the shell runs itself: one behind no wrapper, or only behind builtin, command, noglob,
// nocorrect, or time. a wrapper or find runs it as a child process, which cannot move the shell or set its variables
func inShell(c Call) bool {
	return !slices.ContainsFunc(c.prefix, func(w string) bool {
		return !strings.HasPrefix(w, "-") && !slices.Contains([]string{"builtin", "command", "noglob", "nocorrect", "time"}, w)
	})
}

func (s *state) newCall(rs []*syntax.Redirect, top bool) Call {
	return Call{Loc: s.Loc.clone(), Piped: s.piped, Pipe: s.pipe, Redirs: s.redirs(rs, top)}
}

func (w *walker) newPipe() int {
	w.pipes++
	return w.pipes
}

// declare records an export, local, or declare as a call with no command, so its assignments are checked like a prefix's
func (w *walker) declare(c *syntax.DeclClause, st *state, depth int) error {
	dc := st.newCall(nil, false)
	dc.Env = st.env(c.Args)
	out := callsOf(dc)
	w.calls = append(w.calls, out...)
	if err := w.shellCode(out, nil, st, depth); err != nil {
		return err
	}
	for _, a := range c.Args {
		if err := w.inner(a, st, depth); err != nil {
			return err
		}
		st.assign(a, c.Variant != nil && c.Variant.Value == "export")
	}
	return nil
}

func (w *walker) caseClause(c *syntax.CaseClause, st *state, depth int) error {
	if err := w.inner(c.Word, st, depth); err != nil {
		return err
	}
	arms := []*state{}
	for _, item := range c.Items {
		arm := st.clone()
		if err := w.stmts(item.Stmts, arm, depth); err != nil {
			return err
		}
		arms = append(arms, arm)
	}
	for _, arm := range arms {
		st.merge(arm)
	}
	return nil
}

// loopValues is each value a for loop gives its variable, or nil when the walk cannot know them all
func (s *state) loopValues(items []*syntax.Word) []string {
	var out []string
	for _, item := range items {
		if v, known := s.literal(item); !known || globChars.MatchString(v) || (s.ifs && unquotedExpansion(item)) {
			return nil
		}
		out = append(out, s.fields(item)...)
	}
	return out
}

func (w *walker) forClause(c *syntax.ForClause, st *state, depth int) error {
	var name string
	plain := false
	var values []string
	if it, ok := c.Loop.(*syntax.WordIter); ok {
		name = it.Name.Value
		if !c.Select {
			values = st.loopValues(it.Items)
		}
		plain = len(values) > 0 && !slices.ContainsFunc(values, func(v string) bool {
			return v == "" || v == "." || v == ".." || strings.Contains(v, "/")
		})
	}
	if err := w.inner(c.Loop, st, depth); err != nil {
		return err
	}
	// nested loops multiply, so the cap holds for all of them together
	if n := max(w.repeats, 1) * len(values); n > 0 && n <= maxLoopValues {
		defer func(before int) { w.repeats = before }(w.repeats)
		w.repeats = n
		return w.loop(c, st, depth, func(in *state) error {
			var before map[string]shellVar
			var changed []string
			for _, v := range values {
				pass := in.clone()
				pass.vars[name] = shellVar{value: v, known: true, exported: in.vars[name].exported}
				if err := w.stmts(c.Do, pass, depth); err != nil {
					return err
				}
				for k, now := range pass.vars {
					if before != nil && before[k] != now {
						changed = append(changed, k)
					}
				}
				before = pass.vars
				// a break may end the loop after any value, so what differs between them is unknown
				in.merge(pass)
				in.forget(changed...)
			}
			return nil
		})
	}
	return w.loop(c, st, depth, func(in *state) error {
		if name != "" {
			in.vars[name] = shellVar{exported: in.vars[name].exported, slashFree: plain}
		}
		// select reads the line it picks into REPLY
		if c.Select {
			in.forget("REPLY")
		}
		return w.stmts(c.Do, in, depth)
	})
}

// shellCode walks the shell code each call runs. eval runs its script in this shell, so its cds and assignments stay.
// any other script runs in a child shell, which sees the call's assignments
func (w *walker) shellCode(out []Call, assigns []*syntax.Assign, st *state, depth int) error {
	for _, oc := range out {
		for _, s := range oc.shellCode {
			if oc.Program() == "eval" {
				if err := w.file(s, st, depth+1); err != nil {
					return err
				}
				continue
			}
			child := st.child(oc.Loc)
			// a wrapper's NAME=value words reach the child with values the walk does not track
			for _, kv := range oc.Env {
				name, _, _ := strings.Cut(kv, "=")
				child.vars[name] = shellVar{exported: true}
			}
			for _, a := range assigns {
				child.assign(a, true)
			}
			if err := w.file(s, child, depth+1); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *state) env(assigns []*syntax.Assign) []string {
	var out []string
	for _, a := range assigns {
		if a.Name != nil && !a.Naked {
			out = append(out, a.Name.Value+"="+s.word(a.Value))
		}
	}
	return out
}

// fields is the words w expands to. bash splits an unquoted known value on whitespace, so "rm f" in $x is two words.
// zsh does not, but checking the split form covers both shells. both drop an unquoted expansion that is empty
func (s *state) fields(w *syntax.Word) []string {
	if s.ifs && unquotedExpansion(w) {
		return []string{Unknown}
	}
	if len(w.Parts) == 1 {
		if p, ok := w.Parts[0].(*syntax.ParamExp); ok {
			if v, known := s.value(p); known {
				return strings.Fields(v)
			}
		}
	}
	return []string{s.word(w)}
}

// a zsh glob qualifier that runs code, (e:...:) or (+func), after a glob
var codeQualifier = regexp.MustCompile(`^\([^)]*(e[^A-Za-z0-9\s)]|\+)`)

// zsh's (e) flag runs code even inside quotes, so it is looked for anywhere.
// a glob qualifier is code only when unquoted, so only a top-level literal of a word counts
func runsZshCode(ce *syntax.CallExpr) bool {
	found := false
	syntax.Walk(ce, func(n syntax.Node) bool {
		if p, ok := n.(*syntax.ParamExp); ok && p.Flags != nil && strings.Contains(p.Flags.Value, "e") {
			found = true
		}
		return !found
	})
	if found {
		return true
	}
	for _, w := range ce.Args {
		for _, p := range w.Parts {
			if lit, ok := p.(*syntax.Lit); ok && codeQualifier.MatchString(lit.Value) {
				return true
			}
		}
	}
	return false
}

func (w *walker) inlined(body *syntax.Stmt, st *state, depth int) error {
	if depth > maxDepth {
		return fmt.Errorf("function calls nest more than %d levels deep", maxDepth)
	}
	return w.stmt(body, st, depth)
}

// plainParam is $name or ${name} with no operator, which a known variable can stand in for
func plainParam(p *syntax.ParamExp) bool {
	return p.Param != nil && p.Flags == nil && !p.Excl && !p.Length && !p.Width && !p.IsSet &&
		p.Split == syntax.OptUnset && p.GlobSubst == syntax.OptUnset && p.RcExpand == syntax.OptUnset &&
		p.NestedParam == nil && p.Index == nil && len(p.Modifiers) == 0 && p.Slice == nil &&
		p.Repl == nil && p.Names == 0 && p.Exp == nil
}

func (s *state) value(p *syntax.ParamExp) (string, bool) {
	if v, ok := s.pins[p]; ok {
		return v.value, v.known
	}
	// ${d:?} and ${d?} expand to $d whenever they expand at all, so a known non-empty d stands in for them
	if p.Exp != nil && strings.Contains(p.Exp.Op.String(), "?") {
		bare := *p
		bare.Exp = nil
		if v, ok := s.value(&bare); ok && v != "" {
			return v, true
		}
		return "", false
	}
	if bare, ok := withDefault(p); ok {
		v, known := s.value(bare)
		word, wordKnown := s.literal(p.Exp.Word)
		if !known || !wordKnown {
			return "", false
		}
		return expandOp(p.Exp.Op, v, word)
	}
	if !plainParam(p) {
		return "", false
	}
	v, set := s.vars[p.Param.Value]
	// the shell keeps PWD at the directory it is in, which the walk tracks
	if !set && p.Param.Value == "PWD" && s.Dir != "" {
		return s.Dir, true
	}
	// an either var reads as unknown unless a pin picks its value. a redirect target resolves it through maybeWord
	if v.either && !v.scratch() {
		return "", false
	}
	return v.value, v.known
}

// withDefault is ${x-v}, ${x:-v}, ${x=v}, ${x:=v}, ${x+v}, or ${x:+v} as $x, when it has no other operator
func withDefault(p *syntax.ParamExp) (*syntax.ParamExp, bool) {
	if p.Exp == nil {
		return nil, false
	}
	switch p.Exp.Op {
	case syntax.DefaultUnset, syntax.DefaultUnsetOrNull, syntax.AssignUnset, syntax.AssignUnsetOrNull,
		syntax.AlternateUnset, syntax.AlternateUnsetOrNull:
	default:
		return nil, false
	}
	bare := *p
	bare.Exp = nil
	return &bare, plainParam(&bare)
}

// expandOp is ${x op word} where x holds v. an empty v may be unset, which only the forms with a colon ignore
func expandOp(op syntax.ParExpOperator, v, word string) (string, bool) {
	switch op {
	case syntax.DefaultUnsetOrNull, syntax.AssignUnsetOrNull:
		if v == "" {
			return word, true
		}
		return v, true
	case syntax.AlternateUnsetOrNull:
		if v == "" {
			return "", true
		}
		return word, true
	}
	if v == "" {
		return "", false
	}
	if op == syntax.AlternateUnset {
		return word, true
	}
	return v, true
}

// either is the two values p may hold, when the walk knows it holds one of two but not which.
// an unknown value is a shellVar that is not known
func (s *state) either(p *syntax.ParamExp) (shellVar, shellVar, bool) {
	if _, ok := s.pins[p]; ok {
		return shellVar{}, shellVar{}, false
	}
	if plainParam(p) {
		v := s.vars[p.Param.Value]
		if !v.either || v.scratch() {
			return shellVar{}, shellVar{}, false
		}
		return shellVar{value: v.value, known: v.known}, shellVar{value: v.alt, known: v.altKnown}, true
	}
	if p.Exp != nil && (p.Exp.Op == syntax.ErrorUnset || p.Exp.Op == syntax.ErrorUnsetOrNull) {
		return s.eitherOrStop(p)
	}
	bare, ok := withDefault(p)
	if !ok {
		return shellVar{}, shellVar{}, false
	}
	word, wordKnown := s.literal(p.Exp.Word)
	if _, known := s.value(p); known || !wordKnown {
		return shellVar{}, shellVar{}, false
	}
	if a, b, ok := s.either(bare); ok && a.known && b.known {
		var out [2]shellVar
		out[0].value, out[0].known = expandOp(p.Exp.Op, a.value, word)
		out[1].value, out[1].known = expandOp(p.Exp.Op, b.value, word)
		return out[0], out[1], out[0].known || out[1].known
	}
	// x is unknown: empty or unset gives word, or nothing after +, and any other value gives itself, or word after +
	if p.Exp.Op == syntax.AlternateUnset || p.Exp.Op == syntax.AlternateUnsetOrNull {
		return shellVar{value: word, known: true}, shellVar{known: true}, true
	}
	return shellVar{value: word, known: true}, shellVar{}, true
}

// eitherOrStop is either for ${x?} and ${x:?}. ${x:?} stops the command where x is empty, so x's other value takes its place
func (s *state) eitherOrStop(p *syntax.ParamExp) (shellVar, shellVar, bool) {
	bare := *p
	bare.Exp = nil
	a, b, ok := s.either(&bare)
	if !ok || p.Exp.Op == syntax.ErrorUnset {
		return a, b, ok
	}
	if a.known && a.value == "" {
		a = b
	} else if b.known && b.value == "" {
		b = a
	}
	return a, b, a.known || b.known
}

// fork is the expansions in a call that hold one of two values, a or b. every read of one var shares a fork
type fork struct {
	nodes []*syntax.ParamExp
	a, b  shellVar
}

// forks lists the forks in nodes. a substitution's commands are calls of their own, with forks of their own
func (s *state) forks(nodes ...syntax.Node) []fork {
	var out []fork
	byVar := map[string]int{}
	for _, n := range nodes {
		syntax.Walk(n, func(n syntax.Node) bool {
			switch n := n.(type) {
			case *syntax.CmdSubst, *syntax.ProcSubst, *syntax.ArithmExp:
				return false
			case *syntax.ParamExp:
				a, b, ok := s.either(n)
				if !ok {
					return true
				}
				if plainParam(n) {
					if i, seen := byVar[n.Param.Value]; seen {
						out[i].nodes = append(out[i].nodes, n)
						return false
					}
					byVar[n.Param.Value] = len(out)
				}
				out = append(out, fork{nodes: []*syntax.ParamExp{n}, a: a, b: b})
				return false
			}
			return true
		})
	}
	return out
}

// pinned is s with each expansion of f fixed to v
func (s *state) pinned(f fork, v shellVar) *state {
	c := s.clone()
	if c.pins == nil {
		c.pins = map[*syntax.ParamExp]shellVar{}
	}
	for _, n := range f.nodes {
		c.pins[n] = v
	}
	return c
}

// worlds is a state for each mix of values the call's forks may take, or nil when it has none or too many to walk.
// a call of only assignments sets each var to both values through eitherWord instead
func (s *state) worlds(ce *syntax.CallExpr) []*state {
	if len(ce.Args) == 0 {
		return nil
	}
	var nodes []syntax.Node
	for _, a := range ce.Assigns {
		nodes = append(nodes, a)
	}
	for _, a := range ce.Args {
		nodes = append(nodes, a)
	}
	fs := s.forks(nodes...)
	if len(fs) == 0 || 1<<len(fs) > maxLoopValues {
		return nil
	}
	out := []*state{s}
	for _, f := range fs {
		var next []*state
		for _, w := range out {
			next = append(next, w.pinned(f, f.a), w.pinned(f, f.b))
		}
		out = next
	}
	return out
}

// eitherWord is w as a var that holds one of two values, when w has a single fork
func (s *state) eitherWord(w *syntax.Word) (shellVar, bool) {
	fs := s.forks(w)
	if len(fs) != 1 {
		return shellVar{}, false
	}
	v, known := s.pinned(fs[0], fs[0].a).literal(w)
	alt, altKnown := s.pinned(fs[0], fs[0].b).literal(w)
	if !known {
		v, known, alt, altKnown = alt, altKnown, v, known
	}
	if !known || (altKnown && alt == v) {
		return shellVar{value: v, known: known}, known
	}
	return shellVar{value: v, known: true, either: true, alt: alt, altKnown: altKnown}, true
}

var (
	escaped = regexp.MustCompile(`\\(.)`)
	// the only characters a backslash escapes inside double quotes
	quotedEscape = regexp.MustCompile("\\\\([$`\"\\\\])")
)

// an unknown parameter reads as $name and any other expansion as $(...)
func (s *state) word(w *syntax.Word) string {
	if w == nil {
		return ""
	}
	var b strings.Builder
	for _, p := range w.Parts {
		b.WriteString(s.part(p))
	}
	out := b.String()
	// zsh reads ~name as the directory a variable of that name holds, which the walk does not track as one
	if len(w.Parts) == 0 {
		return out
	}
	if lit, ok := w.Parts[0].(*syntax.Lit); ok && strings.HasPrefix(lit.Value, "~") {
		name, _, _ := strings.Cut(lit.Value[1:], "/")
		if _, set := s.vars[name]; set && name != "" {
			return Unknown + strings.TrimPrefix(out, "~"+name)
		}
	}
	return out
}

// maybeWord renders w for a redirect target once for each mix of values its either vars may hold. word gives each var
// its value, and alts are the other renders that are not empty, which a write check resolves too
func (s *state) maybeWord(w *syntax.Word) (word string, alts []string) {
	if w == nil {
		return "", nil
	}
	var names []string
	syntax.Walk(w, func(n syntax.Node) bool {
		if p, ok := n.(*syntax.ParamExp); ok && p.Param != nil && s.vars[p.Param.Value].either && !slices.Contains(names, p.Param.Value) {
			names = append(names, p.Param.Value)
		}
		return true
	})
	if 1<<len(names) > maxLoopValues {
		return Unknown, nil
	}
	for mix := range 1 << len(names) {
		c := s.clone()
		for i, k := range names {
			v := s.vars[k]
			c.vars[k] = shellVar{value: v.value, known: v.known, exported: v.exported}
			if mix>>i&1 == 1 {
				c.vars[k] = shellVar{value: v.alt, known: v.altKnown, exported: v.exported}
			}
		}
		out := c.word(w)
		if mix == 0 {
			word = out
		} else if out != "" && out != word && !slices.Contains(alts, out) {
			alts = append(alts, out)
		}
	}
	return word, alts
}

// safeName reports a word whose expansions after its last known / are all slash-free, read from the end back.
// what comes before that / is the folder, which the resolver places or leaves unknown on its own
func (s *state) safeName(w *syntax.Word) bool {
	var parts []syntax.WordPart
	var flat func([]syntax.WordPart)
	flat = func(ps []syntax.WordPart) {
		for _, p := range ps {
			if q, ok := p.(*syntax.DblQuoted); ok {
				flat(q.Parts)
			} else {
				parts = append(parts, p)
			}
		}
	}
	flat(w.Parts)
	for _, p := range slices.Backward(parts) {
		text, known := "", true
		switch p := p.(type) {
		case *syntax.Lit, *syntax.SglQuoted:
			text = s.part(p)
		case *syntax.ParamExp:
			text, known = s.value(p)
			if !known && !s.slashFreeParam(p) {
				return false
			}
		case *syntax.CmdSubst:
			text, known = s.scratchSubst(p)
			if !known && !s.slashFreeSubst(p) {
				return false
			}
		case *syntax.ArithmExp:
		default:
			return false
		}
		if known && strings.Contains(text, "/") {
			return true
		}
	}
	return true
}

// slashFreeParam is $RANDOM or $$, while the command has not set it, or a loop variable over plain words
func (s *state) slashFreeParam(p *syntax.ParamExp) bool {
	if !plainParam(p) {
		return false
	}
	v, set := s.vars[p.Param.Value]
	return v.slashFree || (!set && (p.Param.Value == "RANDOM" || p.Param.Value == "$"))
}

// a date format whose directives print no /, as %D and the locale's %x and %c can
var slashFreeDate = regexp.MustCompile(`^\+([^%/]|%[-_0^#]?[YmdHMSsFTjuwyeNzZpabBhAIklV%])*$`)

// slashFreeSubst is $(date +FORMAT) with a format that prints no /, or $(id -u) or $(id -g), when no function shadows them
func (s *state) slashFreeSubst(cs *syntax.CmdSubst) bool {
	if len(cs.Stmts) != 1 || len(cs.Stmts[0].Redirs) > 0 {
		return false
	}
	ce, ok := cs.Stmts[0].Cmd.(*syntax.CallExpr)
	if !ok || len(ce.Assigns) > 0 || len(ce.Args) != 2 {
		return false
	}
	var argv []string
	for _, a := range ce.Args {
		v, known := s.literal(a)
		if !known {
			return false
		}
		argv = append(argv, v)
	}
	if _, fn := s.funcs[argv[0]]; fn {
		return false
	}
	return (argv[0] == "date" && slashFreeDate.MatchString(argv[1])) || (argv[0] == "id" && (argv[1] == "-u" || argv[1] == "-g"))
}

// ScratchMark names the folder the guard stands in for a fresh scratch directory. it has to resolve to an untracked
// path, so the write under it clears the checks, and to start as every scratch folder does
const ScratchMark = "0000-00-00-fresh"

// printsLastLine reports a tail that prints only the last line it reads, such as tail -1
func (s *state) printsLastLine(st *syntax.Stmt) bool {
	ce, ok := st.Cmd.(*syntax.CallExpr)
	// a redirect would take the line instead
	if !ok || len(ce.Assigns) > 0 || len(st.Redirs) > 0 {
		return false
	}
	var words []string
	for _, a := range ce.Args {
		words = append(words, s.word(a))
	}
	return slices.Contains([]string{"tail -1", "tail -n1", "tail -n 1"}, strings.Join(words, " "))
}

// scratchSubst is the fresh directory a command substitution makes, when it runs ~/.agents/bin/new-scratch.sh with a
// plain topic. such a directory is new and untracked, so a write under it is safe. the guard stands a concrete path in
// for it, which the resolver and the other checks then read like any absolute path, so an escape with .. is still caught
func (s *state) scratchSubst(cs *syntax.CmdSubst) (string, bool) {
	if len(cs.Stmts) != 1 || cs.Stmts[0].Cmd == nil {
		return "", false
	}
	cmd := cs.Stmts[0].Cmd
	// the folder is the script's last line, so a tail -1 still prints it
	if pipe, ok := cmd.(*syntax.BinaryCmd); ok && (pipe.Op == syntax.Pipe || pipe.Op == syntax.PipeAll) && s.printsLastLine(pipe.Y) {
		cmd = pipe.X.Cmd
	}
	ce, ok := cmd.(*syntax.CallExpr)
	if !ok || len(ce.Args) != 2 || len(ce.Assigns) > 0 || !canonicalScratch(s.Dir, s.word(ce.Args[0])) {
		return "", false
	}
	// another script of that name, or a topic with a / or .., may print any path
	if topic, known := s.literal(ce.Args[1]); !known || topic == "" || topic == ".." || strings.Contains(topic, "/") {
		return "", false
	}
	root := os.Getenv("HOME")
	if s.Dir != "" {
		if top := workspace.GitOut(s.Dir, "rev-parse", "--show-toplevel"); top != "" {
			root = top
		}
	}
	return filepath.Join(root, ".eric/scratch", ScratchMark), true
}

// canonicalScratch reports a program word that runs $HOME/.agents/bin/new-scratch.sh: that path, or a name PATH finds it by
func canonicalScratch(dir, w string) bool {
	want := filepath.Join(os.Getenv("HOME"), ".agents/bin/new-scratch.sh")
	got := ResolveIn(dir, w)
	if !strings.Contains(w, "/") {
		got, _ = exec.LookPath(w)
	}
	if got == "" {
		return false
	}
	real := workspace.Real(got)
	return filepath.Clean(got) == want || (real != "" && real == workspace.Real(want))
}

func (s *state) part(p syntax.WordPart) string {
	switch p := p.(type) {
	case *syntax.Lit:
		return escaped.ReplaceAllString(p.Value, "$1")
	case *syntax.SglQuoted:
		// $'...' decodes its escapes as printf does, so a literal % is doubled first
		if p.Dollar {
			if v, _, err := expand.Format(&expand.Config{}, strings.ReplaceAll(p.Value, "%", "%%"), nil); err == nil {
				v, _, _ = strings.Cut(v, "\x00")
				return v
			}
		}
		return p.Value
	case *syntax.DblQuoted:
		var b strings.Builder
		for _, q := range p.Parts {
			if lit, ok := q.(*syntax.Lit); ok {
				b.WriteString(quotedEscape.ReplaceAllString(lit.Value, "$1"))
			} else {
				b.WriteString(s.part(q))
			}
		}
		return b.String()
	case *syntax.ParamExp:
		if v, ok := s.value(p); ok {
			return v
		}
		if p.Param == nil {
			return "$"
		}
		// a variable this command set to a value the walk cannot see reads as a substitution, so the guard's own
		// environment never stands in for it
		if _, set := s.vars[p.Param.Value]; set {
			return Unknown
		}
		return "$" + p.Param.Value
	case *syntax.CmdSubst:
		if d, ok := s.scratchSubst(p); ok {
			return d
		}
	case *syntax.ArithmExp:
		return unknownNumber
	case *syntax.ProcSubst:
		// >(...) names a pipe into the command, which is walked on its own
		if p.Op == syntax.CmdOut {
			return "/dev/fd/63"
		}
	}
	return Unknown
}

func (s *state) literal(w *syntax.Word) (string, bool) {
	if w == nil {
		return "", true
	}
	known := true
	syntax.Walk(w, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.ParamExp:
			if _, ok := s.value(n); !ok {
				known = false
			}
			return false
		case *syntax.SglQuoted:
			known = known && !n.Dollar
		case *syntax.CmdSubst:
			// a fresh scratch directory stands in for a known path, so a variable set to it reads as that path
			if _, ok := s.scratchSubst(n); !ok {
				known = false
			}
			return false
		case *syntax.ProcSubst, *syntax.ArithmExp, *syntax.ExtGlob, *syntax.BraceExp:
			known = false
			return false
		}
		return true
	})
	return s.word(w), known
}

// dynamic marks a bare unquoted $var or $(...) that can expand to nothing. ${d:?} fails when empty instead
func (s *state) dynamic(w *syntax.Word) bool {
	if len(w.Parts) != 1 {
		return false
	}
	switch p := w.Parts[0].(type) {
	case *syntax.ParamExp:
		if v, ok := s.value(p); ok {
			return v == ""
		}
		return p.Exp == nil || !strings.Contains(p.Exp.Op.String(), "?")
	case *syntax.CmdSubst:
		return true
	}
	return false
}

var globChars = regexp.MustCompile(`[*?[{]`)

// opaque says why the guard cannot read a command name, or is "" when it can: the name is built from an unknown
// variable, a substitution, a glob or brace, or an escape in $'...'. $HOME and $PWD at the start still name a known directory
func (s *state) opaque(w *syntax.Word) string {
	if s.ifs && unquotedExpansion(w) {
		return "IFS was changed, which splits it"
	}
	return s.opaqueParts(w.Parts)
}

// unquotedExpansion reports a word with a $var or $(...) outside quotes, which a changed IFS splits
func unquotedExpansion(w *syntax.Word) bool {
	return slices.ContainsFunc(w.Parts, func(p syntax.WordPart) bool {
		switch p.(type) {
		case *syntax.ParamExp, *syntax.CmdSubst, *syntax.ArithmExp:
			return true
		}
		return false
	})
}

func (s *state) opaqueParts(parts []syntax.WordPart) string {
	for i, p := range parts {
		switch p := p.(type) {
		case *syntax.Lit:
			if v := p.Value; v != "[" && v != "[[" && globChars.MatchString(v) {
				return "it has a glob or a brace"
			}
		case *syntax.SglQuoted:
			if p.Dollar && strings.Contains(p.Value, `\`) {
				return `it has an escape in $'...'`
			}
		case *syntax.DblQuoted:
			if why := s.opaqueParts(p.Parts); why != "" {
				return why
			}
		case *syntax.ParamExp:
			if _, ok := s.value(p); ok {
				continue
			}
			if i == 0 && p.Param != nil && (p.Param.Value == "HOME" || p.Param.Value == "PWD") && plainParam(p) {
				continue
			}
			return s.unknownParam(p)
		case *syntax.CmdSubst:
			return "it comes from the output of $(...)"
		default:
			return "it comes from an expansion the guard does not evaluate"
		}
	}
	return ""
}

// written is w as the command spells it, cut to a readable length
func written(w *syntax.Word) string {
	var b strings.Builder
	syntax.NewPrinter().Print(&b, w)
	if s := b.String(); len(s) > 60 {
		return s[:60] + "..."
	}
	return b.String()
}

// unknownParam says why the walk has no value for p
func (s *state) unknownParam(p *syntax.ParamExp) string {
	if p.Param == nil {
		return "it comes from an expansion the guard does not evaluate"
	}
	name := "$" + p.Param.Value
	v, set := s.vars[p.Param.Value]
	if pin, ok := s.pins[p]; ok && plainParam(p) {
		v, set = pin, true
	}
	switch {
	case !set && p.Param.Value == "PWD":
		return "the guard cannot tell the directory here"
	case !varName.MatchString(p.Param.Value):
		return name + " is an argument or special parameter, which the guard does not track"
	case !set:
		return name + " is not set in this command, and each Bash call is a new shell"
	case v.either:
		return name + " holds one of two values here, such as when it is set after cd x &&, " +
			"and the command reads too many such values to check each"
	case !v.known:
		return name + " holds a value the guard cannot read, such as $(...) output or what eval, source, read, or a loop set"
	}
	return "it comes from an expansion the guard does not evaluate"
}
