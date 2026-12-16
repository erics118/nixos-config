package shell

import (
	"slices"

	"agent-guard/internal/cli"
)

// valueOpts lists, per program, the options that take a value and how many words that value is,
// so a value is never read as a command, a path, or a subcommand
var valueOpts = map[string][]cli.Option{
	"env":            values("-u -C -S -P -a --unset --chdir --split-string --argv0"),
	"bash":           values("-o +o -O +O --rcfile --init-file"),
	"python":         values("-c -m -W -X -Q"),
	"node":           values("-e -p -r -C --eval --print --require --import --loader --input-type --conditions"),
	"ruby":           values("-e -r -I -C -E -F"),
	"perl":           values("-e -E -I -M -m -F"),
	"sed":            values("-e -f -l --expression --file --line-length"),
	"awk":            values("-f -v -F --file --assign --field-separator"),
	"trap":           values(""),
	"npx":            values("-p -c --package --call"),
	"uvx":            values("-p --from --with --python --index"),
	"nix-shell":      values("-p -I -A --run --command --packages --attr --arg:2 --argstr:2"),
	"darwin-rebuild": values("-I -j -p --flake --option:2 --profile-name --max-jobs --cores --builders"),
	"exec":           values("-a"),
	"doas":           values("-u -C"),
	"ionice":         values("-c -n -p -P -u --class --classdata --pid --pgid --uid"),
	"caffeinate":     values("-w -t"),
	"stdbuf":         values("-i -o -e --input --output --error"),
	"xcrun":          values("--sdk --toolchain -sdk"),
	"flock":          values("-w -E -c --timeout --wait --conflict-exit-code --command"),
	"sudo":           values("-u -g -p -C -D -h -R -T -U --user --group --prompt --close-from --chdir --host --role --type --other-user --command-timeout"),
	"nice":           values("-n --adjustment"),
	"timeout":        values("-s -k --signal --kill-after"),
	"gtimeout":       values("-s -k --signal --kill-after"),
	"xargs": values("-I -J -R -n -P -L -d -E -s -a --max-args --max-lines --max-procs --delimiter --max-chars --arg-file --process-slot-var " +
		"-i:attached --replace:attached"),
	"watch":        values("-n -q --interval --equexit"),
	"arch":         values("-arch -d -e"),
	"sandbox-exec": values("-f -n -p -D"),
	"script":       values("-t -T -I -O -B -E -m -c --command"),
	"nix":          values(nixOpts),
	// the shell subcommands' own options, whose short forms other nix subcommands read differently, as nix build -k
	"nix develop":    values(nixOpts + " " + nixEnvOpts + " --redirect:2 --profile --phase"),
	"nix shell":      values(nixOpts + " " + nixEnvOpts),
	"head":           values("-n -c --lines --bytes"),
	"tail":           values("-n -c --lines --bytes"),
	"pkill":          values("-F -G -g -P -s -t -U -u -L -c --signal --older-than --younger-than"),
	"killall":        values("-F -G -g -P -s -t -U -u -L -c --signal --older-than --younger-than"),
	"rex":            values("-S --server -C --client --timeout --color -s --session -b --block --origin --args -e --eval -a --action --for"),
	"sort":           values("-o -S -T -k -t --output --buffer-size --temporary-directory --key --field-separator --compress-program --files0-from --batch-size --parallel --random-source"),
	"tree":           values("-o -L -P -I -H -T --charset --filelimit --timefmt --sort"),
	"uniq":           values("-f -s -w --skip-fields --skip-chars --check-chars"),
	"cp":             values("-t -S --target-directory --suffix"),
	"mv":             values("-t -S --target-directory --suffix"),
	"ln":             values("-t -S --target-directory --suffix"),
	"install":        values("-m -o -g -t -S --mode --owner --group --target-directory --suffix"),
	"rsync":          values("-e -f -T -B --rsh --filter --exclude --include --rsync-path --log-file --password-file --files-from --temp-dir --partial-dir --backup-dir --suffix --chmod --chown --timeout --port --block-size --max-size --min-size --compare-dest --copy-dest --link-dest"),
	"truncate":       values("-s -r --size --reference"),
	"mkdir":          values("-m --mode"),
	"touch":          values("-t -d -r --date --reference"),
	"tmux":           values("-L -S -f -T -c"),
	"tmux send-keys": values("-c -N -t"),
	"rex send":       values("-b --block -s --session -w --window"),
	// the tmux subcommands that run a shell command, which tmuxScripts reads
	"tmux new-session":    values("-c -e -F -n -s -t -x -y -f"),
	"tmux new-window":     values("-c -e -F -n -t"),
	"tmux split-window":   values("-c -e -F -l -t -p"),
	"tmux respawn-pane":   values("-c -e -t"),
	"tmux respawn-window": values("-c -e -t"),
	"tmux run-shell":      values("-c -d -t"),
	"tmux display-popup":  values("-b -c -d -e -h -s -S -t -T -w -x -y"),
	"tmux pipe-pane":      values("-t"),
	"tmux if-shell":       values("-t"),
	"rg": values("-e -f --regexp --file -t -T -g -m -A -B -C -M -j -r -d -E --type --type-not --glob --iglob --max-count --context --after-context " +
		"--before-context --max-columns --threads --sort --sortr --pre --pre-glob --hostname-bin --hyperlink-format --colors --color " +
		"--encoding --engine --path-separator --replace --max-depth --max-filesize --ignore-file --type-add --type-clear " +
		"--field-match-separator --field-context-separator --context-separator"),
	"fd": values("-t -e -E -d -x -X -S -c -j -C --type --extension --exclude --max-depth --min-depth --exact-depth --changed-within " +
		"--changed-before --owner --size --color --format --max-results --threads --batch-size --and --ignore-file --path-separator " +
		"--search-path --base-directory --exec --exec-batch"),
	"find":     values("-D -f -O"),
	"just":     values("-f -d --justfile --working-directory"),
	"defaults": values("-host"),
	"grep": values("-e -f --regexp --file -m -A -B -C -d -D --include --exclude --exclude-dir --label --color:attached --colour:attached --max-count --context " +
		"--after-context --before-context --binary-files --devices --directories"),
}

// the options every nix subcommand takes with a value
const nixOpts = "-I --include --expr -f --file --inputs-from --extra-experimental-features --experimental-features --log-format " +
	"--store --eval-store --max-jobs -j --cores --reference-lock-file --option:2 --override-input:2 --arg:2 --argstr:2"

const nixEnvOpts = "-s:2 --set-env-var:2 -k --keep-env-var -u --unset-env-var"

// these name another program's grammar
var sameOpts = map[string]string{"egrep": "grep", "fgrep": "grep", "ugrep": "grep", "pgrep": "pkill", "gawk": "awk", "mawk": "awk",
	"sh": "bash", "zsh": "bash", "dash": "bash", "ksh": "bash", "mksh": "bash", "oksh": "bash", "yash": "bash", "gsed": "sed",
	"nixos-rebuild": "darwin-rebuild", "home-manager": "darwin-rebuild", "bunx": "npx"}

// gnuLong is the programs that read options with getopt_long, which takes a unique prefix of a long option's name
var gnuLong = map[string]bool{"grep": true, "sed": true, "sort": true, "rm": true, "cp": true, "mv": true, "ln": true,
	"install": true, "tee": true, "uniq": true, "truncate": true, "tar": true, "rsync": true, "curl": true, "wget": true,
	"head": true, "tail": true, "env": true, "xargs": true, "timeout": true, "gtimeout": true, "nice": true, "stdbuf": true,
	"flock": true, "sudo": true, "awk": true, "ionice": true, "script": true, "mkdir": true, "touch": true, "pkill": true,
	"killall": true, "watch": true}

// value is r.Value, except that an option the guard may read in a form it cannot, such as a prefix of the name,
// makes the value a maybe even beside a plain one
func value(r cli.Result, names ...string) (string, cli.Match) {
	v, m := r.Value(names...)
	if m == cli.Yes && r.Unsure(names...) {
		m = cli.Maybe
	}
	return v, m
}

// values reads options that take one word, or the count after a colon (--option:2)
func values(words string) []cli.Option {
	opts := cli.Opts(words)
	for i := range opts {
		opts[i].Arity = max(opts[i].Arity, 1)
	}
	return opts
}

// only env and sudo skip NAME=value words as their env. to watch or git submodule foreach, such a word starts the script
func specFor(grammar string, leading bool) *cli.Spec {
	if g, ok := sameOpts[grammar]; ok {
		grammar = g
	}
	shell := slices.Contains(shells, grammar)
	return &cli.Spec{Name: grammar, Options: valueOpts[grammar], Partial: true, Interspersed: !leading,
		Env: leading && (grammar == "env" || grammar == "sudo"), Plus: shell, Abbrev: gnuLong[grammar]}
}

// ParseArgs reads words, those after the program or subcommand, as GNU tools do: options anywhere until --
func ParseArgs(grammar string, words []string) cli.Result {
	return cli.Resolve(specFor(grammar, false), slices.Concat([]string{grammar}, words))
}

// LeadingArgs reads only the options before the first operand, as a wrapper, a shell, or git's global options do
func LeadingArgs(grammar string, words []string) cli.Result {
	return cli.Resolve(specFor(grammar, true), slices.Concat([]string{grammar}, words))
}

// GreedyArgs reads as LeadingArgs does, except that an option the grammar does not list takes the next word,
// which the fail-closed second reading of a wrapper needs
func GreedyArgs(grammar string, words []string) cli.Result {
	return cli.ResolveGreedy(specFor(grammar, true), slices.Concat([]string{grammar}, words))
}
