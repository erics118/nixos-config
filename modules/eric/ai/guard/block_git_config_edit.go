package main

import (
	"regexp"
	"slices"
	"strings"

	"agent-guard/internal/cli"
	"agent-guard/internal/shell"
)

// .git/config, config or config.worktree under .git/worktrees or .git/modules, the global ~/.gitconfig,
// and git/config under any XDG config dir. paths are matched cleaned and lowercased, since macOS ignores case
var (
	gitConfigPath = regexp.MustCompile(`(?:^|[/=])(?:\.git/(?:[^/\s]+/)*config(?:\.worktree)?|\.gitconfig|git/config)$`)
	gitConfigName = regexp.MustCompile(`(?:^|[^\w.])(\.git/(?:[^/\s,()]+/)*config(?:\.worktree)?|\.gitconfig|\.config/git/config)\b`)
)

const gitConfigReason = "is a git config file. Change git config with `git config`, and read it with Read or `git config --list --show-origin`."

// HEAD, packed-refs, and the refs folder under .git, worktrees and modules included, which say where each branch points
var gitRefPath = regexp.MustCompile(`(?:^|[/=])\.git/(?:[^/\s]+/)*(?:refs/|head$|packed-refs$)`)

var (
	isGitConfig = pathIs(gitConfigPath)
	isGitRef    = pathIs(gitRefPath)
)

var (
	// userKey is the git config keys only the user sets: the eric-agent section, aliases and includes, which can
	// wrap push or commit, and safe.directory, which turns off git's check on repos another user owns
	userKey = regexp.MustCompile(`^eric-agent(\.|$)|^(alias|include|includeif)\.|^safe\.directory$`)
	// stored, the user also sets the keys whose value is a command git runs later, and the keys that reroute a push.
	// for one command, -c's command keys are walked as shell code instead
	storedKey = regexp.MustCompile(userKey.String() + `|` + shell.GitCommandKey.String() +
		`|^push\.|^remote\..+\.(push|pushurl|mirror)$|^url\..+\.pushinsteadof$`)
	// a git config command that names one of them, or opens the config in an editor, sets it
	userOnlyConfigWord = regexp.MustCompile(storedKey.String() + `|^(-e|--edit|edit)$`)
	// a section rename or removal moves whole sections, so renaming one onto alias, include, or safe sets userKeys
	userSection    = regexp.MustCompile(`^(eric-agent|alias|include|includeif|safe)(\.|$)`)
	sectionCommand = []string{"rename-section", "--rename-section", "remove-section", "--remove-section"}
)

func movesUserSection(r cli.Result) bool {
	words := shell.GitWords(r)
	return r.Under("git", "config") == cli.Yes && slices.ContainsFunc(words, func(w string) bool { return slices.Contains(sectionCommand, w) }) &&
		slices.ContainsFunc(words, func(w string) bool { return userSection.MatchString(strings.ToLower(w)) })
}

// block direct writes to a repo's git config files or refs, so changes go through `git config` and git's commands,
// and keep git config from setting a storedKey, and a -c or --config-env setting from setting a userKey
func blockGitConfigEdit(h *hook) decision {
	for _, c := range h.calls {
		r, ok := c.Git()
		inline := slices.ContainsFunc(c.GitSettings(), func(s shell.GitSetting) bool { return userKey.MatchString(s.Key) })
		if ok && (inline || setsConfigKey(r, userOnlyConfigWord) || movesUserSection(r)) {
			return deny("Only the user sets eric-agent keys, git aliases, git includes, and safe.directory, in git config or with -c or --config-env, and, in git config, keys whose value is a command or that reroute a push. An alias, include, or stored command can wrap push or commit, and safe.directory turns off git's check on repos another user owns.")
		}
	}
	if w, ok := writeOnto(h, isGitConfig); ok {
		return deny(w.report(isGitConfig) + " " + gitConfigReason)
	}
	if w, ok := writeOnto(h, isGitRef); ok {
		return deny(w.report(isGitRef) + " is HEAD or one of git's refs, which say where each branch points. Move branches with git commands, which the commit gate reads.")
	}
	if name, ok := namedByNonReader(h, gitConfigName, isGitConfig); ok {
		return deny(name + " " + gitConfigReason)
	}
	if scriptNames(h, gitConfigName) {
		return deny("This script names a file that " + gitConfigReason)
	}
	return decision{}
}
