// Package cli resolves a command's words against a spec of its program: which words are subcommands,
// which are options and their values, and which are operands. Anything a complete spec cannot settle is
// reported as uncertain. A partial spec lists only the options that take values.
package cli

import (
	"slices"
	"strconv"
	"strings"
)

type Option struct {
	Names []string
	// Arity is how many words the value takes, 0 for a flag
	Arity int
	// Attached marks a value given only in the same word, as --log=3 or -Skey, so the next word is not its value
	Attached bool
	// Inherited marks an option every subcommand below also takes, as git -C or gh -R
	Inherited bool
	Help      bool
}

// Opts reads options from a compact form for hand-written specs: space-separated entries, each its names joined
// by | and then any of :N (takes N values), :attached, :inherited, :help, as in "-f|--file:1 --json:1:attached".
// a modifier it does not know panics, which the spec tests catch when the package loads
func Opts(words string) []Option {
	var out []Option
	for w := range strings.FieldsSeq(words) {
		parts := strings.Split(w, ":")
		o := Option{Names: strings.Split(parts[0], "|")}
		for _, m := range parts[1:] {
			n, err := strconv.Atoi(m)
			switch {
			case err == nil && n > 0:
				o.Arity = n
			case m == "attached":
				o.Attached = true
			case m == "inherited":
				o.Inherited = true
			case m == "help":
				o.Help = true
			default:
				panic("cli.Opts: unknown modifier " + m + " in " + w)
			}
		}
		out = append(out, o)
	}
	return out
}

// Spec is a program or one of its subcommands. a subcommand's name is its key in Sub
type Spec struct {
	Name    string
	Aliases []string
	Sub     map[string]*Spec
	Options []Option
	// Interspersed lets options follow operands, as GNU tools and cobra read them.
	// otherwise the first operand ends the options, as env and sudo read them
	Interspersed bool
	// Abbrev lets a long option be written as a unique prefix of its name, as git and getopt_long allow.
	// a prefix is never expanded, since no generated list is known complete: it may be any option it starts
	Abbrev bool
	// UnknownTakesValue makes an unknown option before the subcommand take the next word, as cobra reads it
	UnknownTakesValue bool
	// Partial lists only the options that take values, so an option it does not list is a flag
	Partial bool
	// Plus reads words that start with + as options too, as a shell's +o
	Plus bool
	// Env skips NAME=value words before the first operand, as env and sudo read them
	Env bool
}

func (s *Spec) child(w string) (*Spec, string) {
	if c, ok := s.Sub[w]; ok {
		return c, w
	}
	for name, c := range s.Sub {
		if slices.Contains(c.Aliases, w) {
			return c, name
		}
	}
	return nil, ""
}
