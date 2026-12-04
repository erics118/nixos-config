package shell

import (
	"slices"
	"strings"
)

// valueOpts lists, per program, the options that take a value and how many words that value is,
// so a value is never read as a command, a path, or a subcommand
var valueOpts = map[string]map[string]int{
	"env":            opts("-u -C -S -P -a --unset --chdir --split-string --argv0"),
	"bash":           opts("-o +o -O +O --rcfile --init-file"),
	"python":         opts("-c -m -W -X -Q"),
	"node":           opts("-e -p -r -C --eval --print --require --import --loader --input-type --conditions"),
	"ruby":           opts("-e -r -I -C -E -F"),
	"perl":           opts("-e -E -I -M -m -F"),
	"sed":            opts("-e -f -l --expression --file --line-length"),
	"awk":            opts("-f -v -F --file --assign --field-separator"),
	"trap":           opts(""),
	"npx":            opts("-p -c --package --call"),
	"uvx":            opts("-p --from --with --python --index"),
	"nix-shell":      opts("-p -I -A --run --command --packages --attr --arg:2 --argstr:2"),
	"darwin-rebuild": opts("-I -j -p --flake --option:2 --profile-name --max-jobs --cores --builders"),
	"exec":           opts("-a"),
	"doas":           opts("-u -C"),
	"ionice":         opts("-c -n -p -P -u --class --classdata --pid --pgid --uid"),
	"caffeinate":     opts("-w -t"),
	"stdbuf":         opts("-i -o -e --input --output --error"),
	"xcrun":          opts("--sdk --toolchain -sdk"),
	"flock":          opts("-w -E -c --timeout --wait --conflict-exit-code --command"),
	"sudo":           opts("-u -g -p -C -D -h -R -T -U --user --group --prompt --close-from --chdir --host --role --type --other-user --command-timeout"),
	"nice":           opts("-n --adjustment"),
	"timeout":        opts("-s -k --signal --kill-after"),
	"gtimeout":       opts("-s -k --signal --kill-after"),
	"xargs":          opts("-I -J -R -n -P -L -d -E -s -a --max-args --max-lines --max-procs --delimiter --max-chars --arg-file --process-slot-var"),
	"watch":          opts("-n -q --interval --equexit"),
	"arch":           opts("-arch -d -e"),
	"sandbox-exec":   opts("-f -n -p -D"),
	"script":         opts("-t -T -I -O -B -E -m -c --command"),
	"nix":            opts(nixOpts),
	// the shell subcommands' own options, whose short forms other nix subcommands read differently, as nix build -k
	"nix develop":    opts(nixOpts + " " + nixEnvOpts + " --redirect:2 --profile --phase"),
	"nix shell":      opts(nixOpts + " " + nixEnvOpts),
	"head":           opts("-n -c --lines --bytes"),
	"tail":           opts("-n -c --lines --bytes"),
	"pkill":          opts("-F -G -g -P -s -t -U -u -L -c --signal --older-than --younger-than"),
	"killall":        opts("-F -G -g -P -s -t -U -u -L -c --signal --older-than --younger-than"),
	"rex":            opts("-S --server -C --client --timeout --color -s --session -b --block --origin --args -e --eval -a --action --for"),
	"sort":           opts("-o -S -T -k -t --output --buffer-size --temporary-directory --key --field-separator --compress-program --files0-from --batch-size --parallel --random-source"),
	"tree":           opts("-o -L -P -I -H -T --charset --filelimit --timefmt --sort"),
	"uniq":           opts("-f -s -w --skip-fields --skip-chars --check-chars"),
	"cp":             opts("-t -S --target-directory --suffix"),
	"mv":             opts("-t -S --target-directory --suffix"),
	"ln":             opts("-t -S --target-directory --suffix"),
	"install":        opts("-m -o -g -t -S --mode --owner --group --target-directory --suffix"),
	"rsync":          opts("-e -f -T -B --rsh --filter --exclude --include --rsync-path --log-file --password-file --files-from --temp-dir --partial-dir --backup-dir --suffix --chmod --chown --timeout --port --block-size --max-size --min-size --compare-dest --copy-dest --link-dest"),
	"truncate":       opts("-s -r --size --reference"),
	"mkdir":          opts("-m --mode"),
	"touch":          opts("-t -d -r --date --reference"),
	"tmux":           opts("-L -S -f -T -c"),
	"tmux send-keys": opts("-c -N -t"),
	"rex send":       opts("-b --block -s --session -w --window"),
	// the tmux subcommands that run a shell command, which tmuxScripts reads
	"tmux new-session":    opts("-c -e -F -n -s -t -x -y -f"),
	"tmux new-window":     opts("-c -e -F -n -t"),
	"tmux split-window":   opts("-c -e -F -l -t -p"),
	"tmux respawn-pane":   opts("-c -e -t"),
	"tmux respawn-window": opts("-c -e -t"),
	"tmux run-shell":      opts("-c -d -t"),
	"tmux display-popup":  opts("-b -c -d -e -h -s -S -t -T -w -x -y"),
	"tmux pipe-pane":      opts("-t"),
	"tmux if-shell":       opts("-t"),
	"rg": opts("-e -f --regexp --file -t -T -g -m -A -B -C -M -j -r -d -E --type --type-not --glob --iglob --max-count --context --after-context " +
		"--before-context --max-columns --threads --sort --sortr --pre --pre-glob --hostname-bin --hyperlink-format --colors --color " +
		"--encoding --engine --path-separator --replace --max-depth --max-filesize --ignore-file --type-add --type-clear " +
		"--field-match-separator --field-context-separator --context-separator"),
	"fd": opts("-t -e -E -d -x -X -S -c -j --type --extension --exclude --max-depth --min-depth --exact-depth --changed-within " +
		"--changed-before --owner --size --color --format --max-results --threads --batch-size --and --ignore-file --path-separator " +
		"--search-path --base-directory"),
	"grep": opts("-e -f --regexp --file -m -A -B -C -d -D --include --exclude --exclude-dir --label --color --colour --max-count --context " +
		"--after-context --before-context --binary-files --devices --directories"),
}

// the options every nix subcommand takes with a value
const nixOpts = "-I --include --expr -f --file --inputs-from --extra-experimental-features --experimental-features --log-format " +
	"--store --eval-store --max-jobs -j --cores --reference-lock-file --option:2 --override-input:2 --arg:2 --argstr:2"

// the environment options nix develop and nix shell take with a value
const nixEnvOpts = "-s:2 --set-env-var:2 -k --keep-env-var -u --unset-env-var"

// these name another program's grammar
var sameOpts = map[string]string{"egrep": "grep", "fgrep": "grep", "ugrep": "grep", "pgrep": "pkill", "gawk": "awk", "mawk": "awk",
	"sh": "bash", "zsh": "bash", "dash": "bash", "ksh": "bash", "mksh": "bash", "oksh": "bash", "yash": "bash", "gsed": "sed",
	"nixos-rebuild": "darwin-rebuild", "home-manager": "darwin-rebuild", "bunx": "npx"}

// opts reads a list of options that take one word, or the count after a colon (--option:2)
func opts(words string) map[string]int {
	m := map[string]int{}
	for _, w := range strings.Fields(words) {
		name, n, _ := strings.Cut(w, ":")
		m[name] = 1
		if n == "2" {
			m[name] = 2
		}
	}
	return m
}

func optsFor(grammar string) map[string]int {
	if g, ok := sameOpts[grammar]; ok {
		grammar = g
	}
	return valueOpts[grammar]
}

// an Opt is one option as the program reads it, with its value words. word is the index of the word that holds
// the last value, or the option itself when it has none. this reader serves tools with no cli spec, where an
// unlisted option reads as a flag. internal/cli resolves the CLIs whose specs are complete enough to answer maybe
type Opt struct {
	Name   string
	Values []string
	Word   int
}

// Args is a command's words split into options and operands. pathspecs are the operands after --
type Args struct {
	Opts      []Opt
	Operands  []string
	Pathspecs []string
	// End is the index of the first word past the options, when the read stopped at an operand
	End int
}

func (a Args) Has(names ...string) bool {
	return slices.ContainsFunc(a.Opts, func(o Opt) bool { return slices.Contains(names, o.Name) })
}

// Value is the last value of the last of names given
func (a Args) Value(names ...string) (string, bool) {
	for i := len(a.Opts) - 1; i >= 0; i-- {
		if o := a.Opts[i]; slices.Contains(names, o.Name) && len(o.Values) > 0 {
			return o.Values[len(o.Values)-1], true
		}
	}
	return "", false
}

// ParseArgs reads words, those after the program or subcommand, as GNU tools do: options anywhere until --
func ParseArgs(grammar string, words []string) Args { return readArgs(grammar, words, false, false) }

// LeadingArgs reads only the options before the first operand, as a wrapper, a shell, or git's global options do.
// a NAME=value word among them, as env takes, counts with the options
func LeadingArgs(grammar string, words []string) Args { return readArgs(grammar, words, true, false) }

// readArgs splits a cluster such as -vC dir the way getopt does: letters up to the first that takes a value,
// whose value is the rest of the word or the next words. a shell also takes options that start with +.
// greedy reads an option the grammar does not list as one that takes the next word, which a fail-closed second reading needs
func readArgs(grammar string, words []string, leading, greedy bool) Args {
	table := optsFor(grammar)
	plus := slices.Contains(shells, grammar)
	r := Args{End: len(words)}
	take := func(name string, n, i int) int {
		o := Opt{Name: name, Word: i}
		for k := 0; k < n && i+1 < len(words); k++ {
			i++
			o.Values, o.Word = append(o.Values, words[i]), i
		}
		r.Opts = append(r.Opts, o)
		return i
	}
	for i := 0; i < len(words); i++ {
		w := words[i]
		n, listed := table[w]
		switch {
		case w == "--":
			r.Pathspecs = words[i+1:]
			r.Operands = append(r.Operands, r.Pathspecs...)
			r.End = min(r.End, i+1)
			return r
		case len(w) < 2 || !(w[0] == '-' || (plus && w[0] == '+')):
			// a NAME=value word before a command is its env, but a shell's first operand is its script or file
			if leading && (plus || !envWord.MatchString(w)) {
				r.End = i
				r.Operands = words[i:]
				return r
			}
			if !leading {
				r.Operands = append(r.Operands, w)
			}
		case strings.HasPrefix(w, "--"):
			name, value, attached := strings.Cut(w, "=")
			if attached {
				r.Opts = append(r.Opts, Opt{Name: name, Values: []string{value}, Word: i})
			} else if n = table[name]; n > 0 || (greedy && !listed) {
				i = take(name, max(n, 1), i)
			} else {
				r.Opts = append(r.Opts, Opt{Name: name, Word: i})
			}
		// a single-dash word option such as -arch or -sdk
		case listed && len(w) > 2:
			i = take(w, n, i)
		default:
			for j := 1; j < len(w); j++ {
				name := w[:1] + w[j:j+1]
				n, listed := table[name]
				if n == 0 && !(greedy && !listed && j == len(w)-1) {
					r.Opts = append(r.Opts, Opt{Name: name, Word: i})
					continue
				}
				if j+1 < len(w) {
					r.Opts = append(r.Opts, Opt{Name: name, Values: []string{w[j+1:]}, Word: i})
				} else {
					i = take(name, max(n, 1), i)
				}
				break
			}
		}
	}
	return r
}
