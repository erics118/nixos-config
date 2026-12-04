package specs

import "agent-guard/internal/cli"

// Runners is the programs that run a command after a subcommand, as in uv run pytest: their global options, that
// subcommand, and its options, which stop at the command. the option lists may be partial, so an unknown one
// leaves the command hidden
var Runners = map[string]*cli.Spec{
	"uv": {Name: "uv", Options: cli.Opts(`-q|--quiet -v|--verbose --color:1 --native-tls --offline --allow-insecure-host:1
		--no-progress --directory:1 --project:1 --config-file:1 --no-config --cache-dir:1 -n|--no-cache --managed-python
		--no-managed-python --no-python-downloads --preview --no-preview`),
		Sub: map[string]*cli.Spec{"run": {Options: cli.Opts(`-w|--with:1 -p|--python:1 --project:1 --directory:1 --env-file:1
			--group:1 --extra:1 --package:1 --index:1 --from:1`)}}},
	"poetry": {Name: "poetry", Options: cli.Opts(`-q|--quiet -v|--verbose -n|--no-interaction --ansi --no-ansi --no-plugins
		--no-cache -C|--directory:1 -P|--project:1`),
		Sub: map[string]*cli.Spec{"run": {}}},
	"pnpm": {Name: "pnpm", Options: cli.Opts(`-C|--dir:1 -F|--filter:1 -w|--workspace-root -r|--recursive -s|--silent
		--reporter:1 --loglevel:1 --stream --aggregate-output --color --no-color`),
		Sub: map[string]*cli.Spec{
			"exec": {Options: cli.Opts("-C|--dir:1 -F|--filter:1")},
			"dlx":  {Options: dlx},
		}},
	"yarn": {Name: "yarn", Sub: map[string]*cli.Spec{"dlx": {Options: dlx}}},
	"bun":  {Name: "bun", Sub: map[string]*cli.Spec{"x": {Options: dlx}}},
}

// dlx is the options of the runners that fetch a package and run it, as npx does
var dlx = cli.Opts("-p|--package:1 -c|--call:1")
