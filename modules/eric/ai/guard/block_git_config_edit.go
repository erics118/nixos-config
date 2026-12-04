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

var isGitConfig = pathIs(gitConfigPath)

var (
	// userKey is the git config keys only the user sets: the eric-agent section, aliases and includes, which can
	// wrap push or commit, and safe.directory, which turns off git's check on repos another user owns
	userKey = regexp.MustCompile(`^eric-agent(\.|$)|^(alias|include|includeif)\.|^safe\.directory$`)
	// a git config command that names one of them, or opens the config in an editor, sets it
	userOnlyConfigWord = regexp.MustCompile(userKey.String() + `|^(-e|--edit|edit)$`)
	// a section rename or removal moves whole sections, so renaming one onto alias, include, or safe sets userKeys
	userSection    = regexp.MustCompile(`^(eric-agent|alias|include|includeif|safe)(\.|$)`)
	sectionCommand = []string{"rename-section", "--rename-section", "remove-section", "--remove-section"}
)

// movesUserSection reports a git config section rename or removal that names a userSection, from or to
func movesUserSection(r cli.Result) bool {
	words := shell.GitWords(r)
	return r.Under("git", "config") == cli.Yes && slices.ContainsFunc(words, func(w string) bool { return slices.Contains(sectionCommand, w) }) &&
		slices.ContainsFunc(words, func(w string) bool { return userSection.MatchString(strings.ToLower(w)) })
}

// block direct writes to a repo's git config files, so config changes go through `git config`,
// and keep git config, or a -c or --config-env setting, from setting a userKey
func blockGitConfigEdit(h *hook) decision {
	for _, c := range h.calls {
		r, ok := c.Git()
		inline := slices.ContainsFunc(c.GitSettings(), func(s shell.GitSetting) bool { return userKey.MatchString(s.Key) })
		if ok && (inline || setsConfigKey(r, userOnlyConfigWord) || movesUserSection(r)) {
			return deny("Only the user sets eric-agent keys, git aliases, git includes, and safe.directory, in git config or with -c or --config-env, since an alias or include can wrap push or commit, and safe.directory turns off git's check on repos another user owns.")
		}
	}
	if w, ok := writeOnto(h, isGitConfig); ok {
		return deny(w.report(isGitConfig) + " " + gitConfigReason)
	}
	// git config is the way to change one
	if name, ok := namedByNonReader(h, gitConfigName, isGitConfig); ok {
		return deny(name + " " + gitConfigReason)
	}
	if scriptNames(h, gitConfigName) {
		return deny("This script names a file that " + gitConfigReason)
	}
	return decision{}
}
