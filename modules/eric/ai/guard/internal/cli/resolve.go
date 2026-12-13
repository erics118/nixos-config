package cli

import (
	"regexp"
	"slices"
	"strings"
)

var EnvWord = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

// Match is a yes, a no, or a maybe, when the words do not settle it. the checks fail closed by one rule:
// what makes a command dangerous needs only to be Possible, and what makes it safe must be Yes
type Match int

const (
	No Match = iota
	Maybe
	Yes
)

// Possible is a match a deny should treat as true
func (m Match) Possible() bool { return m != No }

// Opt is one option as the words give it
type Opt struct {
	// Option is the spec's option, or nil for one the spec does not list. a partial spec guesses one instead
	Option *Option
	// Name is the option as written. for an unknown short option it is the rest of its cluster,
	// whose letters may be values
	Name   string
	Values []string
	// Word is the index of the option's word, and Last of the word that holds its last value, or Word for none
	Word, Last int
	// AfterUnknown marks an option after an unknown one, which may have taken it as its value
	AfterUnknown bool
	// Guessed marks a flag a partial spec does not list, whose Option holds only its name as written
	Guessed bool
}

// Is reports an option the spec knows by any of names
func (o Opt) Is(names ...string) bool {
	return o.Option != nil && slices.ContainsFunc(o.Option.Names, func(n string) bool { return slices.Contains(names, n) })
}

// Result is a command's words read by its program's spec
type Result struct {
	// Words is argv, the program first
	Words []string
	// Path is the program and the subcommands the words name, as the spec spells them
	Path []string
	// PathWords is the index in Words of each word of Path
	PathWords []int
	// Resolved is false when the words may name a different subcommand than Path: an unknown option before
	// the subcommand, or a word the spec does not list as one
	Resolved bool
	Opts     []Opt
	Operands []string
	// Pathspecs is the operands after --, which no option reads
	Pathspecs []string
	// End is the index of the first operand when it or a -- ended the options, else len(argv)
	End int
	// abbrev records that the command reads long option prefixes, so an unknown long option may be one
	abbrev bool
}

// Resolve reads argv, the program and its words, by root
func Resolve(root *Spec, argv []string) Result { return resolve(root, argv, false) }

// ResolveGreedy reads argv as Resolve does, except that an option the spec does not list takes the next word,
// where options stop at the first operand. a wrapper checks this reading too, since the option may take one
func ResolveGreedy(root *Spec, argv []string) Result { return resolve(root, argv, true) }

func resolve(root *Spec, argv []string, greedy bool) Result {
	r := Result{Words: argv, Path: []string{root.Name}, PathWords: []int{0}, Resolved: true, End: len(argv)}
	scope := []*Spec{root}
	done := func() Result {
		r.abbrev = scope[len(scope)-1].Abbrev
		return r
	}
	unknown := false
	for i := 1; i < len(argv); i++ {
		node := scope[len(scope)-1]
		w := argv[i]
		if w == "--" {
			r.End = i + 1
			r.operands(argv, i+1, len(argv))
			r.Pathspecs = argv[i+1:]
			return done()
		}
		if len(w) > 1 && (w[0] == '-' || (node.Plus && w[0] == '+')) {
			leading := node.Sub != nil && r.Resolved
			var known bool
			from := len(r.Opts)
			takeNext := (leading && node.UnknownTakesValue) || (greedy && node.Sub == nil && !node.Interspersed)
			i, known = r.option(scope, argv, i, unknown, takeNext)
			for k := from; k < len(r.Opts); k++ {
				r.Opts[k].Last = i
			}
			if !known {
				unknown = true
				if leading {
					r.Resolved = false
				}
			}
			continue
		}
		if node.Env && !node.Interspersed && EnvWord.MatchString(w) {
			continue
		}
		if node.Sub != nil && r.Resolved {
			if c, name := node.child(w); c != nil {
				scope = append(scope, c)
				r.Path = append(r.Path, name)
				r.PathWords = append(r.PathWords, i)
				continue
			}
			r.Resolved = false
		}
		if !node.Interspersed {
			r.End = i
			r.operands(argv, i, len(argv))
			return done()
		}
		r.operands(argv, i, i+1)
	}
	return done()
}

func (r *Result) operands(argv []string, from, to int) {
	for i := from; i < to; i++ {
		r.Operands = append(r.Operands, argv[i])
	}
}

// option returns the index of the option's last word, and whether the spec knows it.
// a partial spec reads an unlisted option as a flag named as written, so it knows every option
func (r *Result) option(scope []*Spec, argv []string, i int, afterUnknown, takeNext bool) (int, bool) {
	w, start := argv[i], i
	partial := scope[len(scope)-1].Partial
	add := func(o *Option, name string, values ...string) {
		r.Opts = append(r.Opts, Opt{Option: o, Name: name, Values: values, Word: start, AfterUnknown: afterUnknown})
	}
	guess := func(name string, values ...string) {
		add(&Option{Names: []string{name}}, name, values...)
		r.Opts[len(r.Opts)-1].Guessed = true
	}
	next := func() {
		if takeNext && i+1 < len(argv) {
			r.Opts[len(r.Opts)-1].Values = []string{argv[i+1]}
			i++
		}
	}
	take := func(o *Option) []string {
		if o.Attached || o.Arity == 0 {
			return nil
		}
		end := min(i+o.Arity, len(argv)-1)
		values := argv[i+1 : end+1]
		i = end
		return values
	}
	// a single-dash word option such as find's -exec
	if o := find(scope, w); o != nil && !strings.HasPrefix(w, "--") && len(w) > 2 {
		add(o, w, take(o)...)
		return i, true
	}
	if strings.HasPrefix(w, "--") {
		name, value, attached := strings.Cut(w, "=")
		o := find(scope, name)
		switch {
		case o == nil && partial && attached:
			guess(name, value)
		case o == nil && partial:
			guess(name)
			next()
		case o == nil && attached:
			add(nil, name, value)
			return i, false
		case o == nil:
			add(nil, name)
			next()
			return i, false
		case attached:
			add(o, name, value)
		default:
			add(o, name, take(o)...)
		}
		return i, true
	}
	for j := 1; j < len(w); j++ {
		name := w[:1] + w[j:j+1]
		o := find(scope, name)
		if o == nil && partial {
			guess(name)
			if j == len(w)-1 {
				next()
			}
			continue
		}
		if o == nil {
			// the rest of the cluster may be this option's value, so it is kept as written.
			// or its letters are flags and the last takes the next word, which next reads where it may
			add(nil, w[:1]+w[j:])
			next()
			return i, false
		}
		if o.Arity == 0 {
			add(o, name)
			continue
		}
		if j+1 < len(w) {
			add(o, name, w[j+1:])
		} else {
			add(o, name, take(o)...)
		}
		break
	}
	return i, true
}

// find is the option named name: the innermost spec's own options, then each outer spec's inherited ones
func find(scope []*Spec, name string) *Option {
	for k, s := range slices.Backward(scope) {
		opts := s.Options
		for i := range opts {
			if (k == len(scope)-1 || opts[i].Inherited) && slices.Contains(opts[i].Names, name) {
				return &opts[i]
			}
		}
	}
	return nil
}

// Is reports whether the words name exactly path, the program first
func (r Result) Is(path ...string) Match {
	if slices.Equal(r.Path, path) && r.Resolved {
		return Yes
	}
	if !r.Resolved && len(r.Path) <= len(path) && slices.Equal(r.Path, path[:len(r.Path)]) {
		return Maybe
	}
	return No
}

// Under reports whether the words name path or a subcommand below it
func (r Result) Under(path ...string) Match {
	if len(r.Path) >= len(path) && slices.Equal(r.Path[:len(path)], path) {
		return Yes
	}
	return r.Is(path...)
}

func (r Result) Has(names ...string) Match {
	_, m := r.Value(names...)
	return m
}

// own is the options of the deepest command named: those after its word, and any a group passes down.
// a global option before it is another command's, so git -C is not commit -C
func (r Result) own() []Opt {
	start := 0
	if len(r.PathWords) > 0 {
		start = r.PathWords[len(r.PathWords)-1]
	}
	return slices.DeleteFunc(slices.Clone(r.Opts), func(o Opt) bool {
		return o.Word < start && (o.Option == nil || !o.Option.Inherited)
	})
}

// Value is the last value of the last of names given, and whether it is given
func (r Result) Value(names ...string) (string, Match) {
	got := No
	value := ""
	for _, o := range r.own() {
		if !o.Is(names...) {
			continue
		}
		v := ""
		if len(o.Values) > 0 {
			v = o.Values[len(o.Values)-1]
		}
		if o.AfterUnknown {
			if got == No {
				got, value = Maybe, v
			}
			continue
		}
		got, value = Yes, v
	}
	if got != No {
		return value, got
	}
	if r.mayBe(names) {
		return "", Maybe
	}
	return "", No
}

// Values is every value of the options named, in order, for an option such as sed's -e that adds up
func (r Result) Values(names ...string) []string {
	var out []string
	for _, o := range r.own() {
		if o.Is(names...) {
			out = append(out, o.Values...)
		}
	}
	return out
}

// Unsure reports an option the words may give in a form the spec cannot read, such as a prefix of a long name,
// whose value is then unknown even beside a plain one
func (r Result) Unsure(names ...string) bool { return r.mayBe(names) }

// mayBe reports an unknown option that may be one of names: a prefix of a long name where prefixes are read,
// or a short cluster that holds one of the letters. a long option a partial spec guessed may be a prefix too
func (r Result) mayBe(names []string) bool {
	for _, o := range r.own() {
		if o.Option != nil && !(o.Guessed && strings.HasPrefix(o.Name, "--")) {
			continue
		}
		for _, n := range names {
			switch {
			case strings.HasPrefix(o.Name, "--"):
				if r.abbrev && strings.HasPrefix(n, o.Name) {
					return true
				}
			case len(n) == 2 && n[0] == '-' && strings.Contains(o.Name[1:], n[1:]):
				return true
			}
		}
	}
	return false
}

func (r Result) Unknown() []Opt {
	return slices.DeleteFunc(slices.Clone(r.Opts), func(o Opt) bool { return o.Option != nil })
}

// Help reports words that only print help: a help option no unknown option may have taken as its value
func (r Result) Help() bool {
	return slices.ContainsFunc(r.Opts, func(o Opt) bool { return o.Option != nil && o.Option.Help && !o.AfterUnknown })
}
