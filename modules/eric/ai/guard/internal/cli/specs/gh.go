// Package specs holds the command specs the guard resolves words against. The *_gen.go files are written by
// gen/main.go from each tool's own description, and `just guard-specs` checks them against the installed tools.
package specs

import (
	"agent-guard/internal/cli"
)

// GH is gh: the generated commands, the extensions installed in modules/eric/git.nix, and help and version
var GH = &cli.Spec{
	Name: "gh", Interspersed: true, UnknownTakesValue: true,
	// gh reads the whole line against the command it finds, so -R and --hostname may come before the subcommand
	Options: cli.Opts("-h|--help:help:inherited --version:help -R|--repo:1:inherited --hostname:1:inherited"),
	Sub:     overlay(ghGenerated, ghHand),
}

var ghHand = map[string]*cli.Spec{
	"help":    {Interspersed: true},
	"version": {},
	// an option whose value form its help leaves unclear is read as taking a value, so it cannot hide --no-fix
	"actions-lock": {Interspersed: true, Options: cli.Opts(`--accept-moved -A|--allow-all-runners --allow-runners:1
		--fail-on-warning --hostname:1 --ignore-local-actions:1 --json:1:attached --migrate-local-actions:1 --no-fix
		--no-interactive --no-narrow --no-onboard --profile:1 --relock --verify --verify-local -v|--version:help`)},
	"dash": {Interspersed: true},
	"markdown-preview": {Interspersed: true, Options: cli.Opts(`--dark-mode --disable-auto-open --disable-reload --host:1
		--light-mode --markdown-mode -p|--port:1 --verbose --version:help`)},
	// gh-notify reads its options with getopts 'e:f:n:u:pawsrh', which stops at the first operand
	"notify":  {Options: cli.Opts("-e:1 -f:1 -n:1 -u:1 -p -a -w -s -r")},
	"skyline": {Interspersed: true, Options: cli.Opts("-a|--art-only -d|--debug -f|--full -o|--output:1 -u|--user:1 -w|--web -y|--year:1")},
}
