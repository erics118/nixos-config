package specs

import (
	"maps"

	"agent-guard/internal/cli"
)

// Git is git: its global options, as git.c reads them before the subcommand, and the generated subcommands.
// git takes no prefix of a global option, and its first operand is the subcommand or an alias
var Git = &cli.Spec{
	Name: "git",
	Options: cli.Opts(`-h|--help:help:inherited --git-completion-helper|--git-completion-helper-all:help:inherited
		-v|--version:help -C:1 -c:1 --config-env:1 --git-dir:1 --work-tree:1 --namespace:1 --attr-source:1
		--exec-path:1:attached --list-cmds:1:attached --html-path --man-path --info-path -p|--paginate -P|--no-pager
		--bare --no-replace-objects --no-lazy-fetch --no-optional-locks --no-advice --literal-pathspecs --glob-pathspecs
		--noglob-pathspecs --icase-pathspecs`),
	Sub: overlay(gitGenerated, map[string]*cli.Spec{"config": withOptions(gitGenerated["config"], configLegacy)}),
}

// git config still reads its older form, git config [<options>] <name> [<value>], whose options its -h no longer
// lists. these come from git-config(1)'s deprecated modes. a prefix of one stays unknown, as every prefix does
var configLegacy = cli.Opts(`--get --get-all --get-regexp --get-urlmatch --get-color --get-colorbool -l|--list
	--replace-all --add --unset --unset-all --rename-section --remove-section -e|--edit --global --system --local
	--worktree -f|--file:1 --blob:1 --type:1 --no-type --bool --int --bool-or-int --path --expiry-date -z|--null
	--name-only --show-origin --show-scope --default:1 --comment:1 --fixed-value --includes --no-includes`)

// overlay is the generated subcommands with the hand-written ones in place of any of the same name
func overlay(generated, hand map[string]*cli.Spec) map[string]*cli.Spec {
	out := maps.Clone(generated)
	maps.Copy(out, hand)
	return out
}

// withOptions is a copy of s that takes opts as its options
func withOptions(s *cli.Spec, opts []cli.Option) *cli.Spec {
	c := *s
	c.Options = opts
	return &c
}
