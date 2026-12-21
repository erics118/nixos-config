package main

import (
	"regexp"
	"slices"
	"strings"

	"agent-guard/internal/shell"
)

// prompt before a jobctl command (~/dev/jobs) that sends a job application or clears the record that one was sent.
// a sent application cannot be taken back. help and a dry run send nothing, so they pass.
// a subcommand held in a variable or a shell function is denied, since the agent can write it out
func askJobSend(h *hook) decision {
	if slices.ContainsFunc(h.calls, func(c shell.Call) bool { return hidesJobctl(jobctlArgs(c)) }) {
		return deny("The guard cannot tell which jobctl command this runs, since a variable or a shell function holds it. Write each jobctl command out in full.")
	}
	if slices.ContainsFunc(h.calls, func(c shell.Call) bool { return sendsJob(jobctlArgs(c)) }) ||
		slices.ContainsFunc(h.interpreterCalls(), func(c shell.Call) bool { return shell.LineMatch(jobSendText, c.ScriptText()) }) {
		return ask("This sends a job application, or clears the record that one was sent. Approve it, or run it yourself.")
	}
	return decision{}
}

// jobSendText is such a command inside a python or node script, as one string or as a list of words
var jobSendText = regexp.MustCompile(`(jobctl|cli\.ts)["', ]+(submit|unsent)\b|(jobctl|cli\.ts)\b.*--(submit|again)\b`)

// jobctlArgs is what a call passes jobctl, run by name or as its source file, or nil for any other program
func jobctlArgs(c shell.Call) []string {
	if p := c.Program(); p == "jobctl" || p == "cli.ts" {
		return dropLeadingFlags(c.Args())
	} else if !slices.Contains([]string{"node", "tsx", "bun", "deno"}, p) {
		return nil
	}
	i := slices.IndexFunc(c.Argv, func(w string) bool { return shell.Base(w) == "cli.ts" })
	if i < 0 {
		return nil
	}
	return dropLeadingFlags(c.Argv[i+1:])
}

// jobctl's own options, such as --no-backup, come before the subcommand and take no value
func dropLeadingFlags(args []string) []string {
	for len(args) > 0 && strings.HasPrefix(args[0], "-") && args[0] != "--help" && args[0] != "-h" {
		args = args[1:]
	}
	return args
}

func sendsJob(args []string) bool {
	switch shell.At(args, 0) {
	case "submit":
		// submit code takes no --dry-run of its own, so with one it still sends
		dry := slices.Contains(args, "--dry-run") && !slices.Contains(args, "code")
		return !dry && !asksHelp(args)
	case "unsent":
		return !asksHelp(args)
	case "apply", "batch":
		return slices.ContainsFunc(args, func(w string) bool {
			return strings.HasPrefix(w, "--submit") || strings.HasPrefix(w, "--again")
		})
	}
	return false
}

// shell.Unknown starts with $ too
func hidesJobctl(args []string) bool { return strings.HasPrefix(shell.At(args, 0), "$") }

// asksHelp holds only when help is the last word and no -- makes it an argument
func asksHelp(args []string) bool {
	last := args[len(args)-1]
	return (last == "--help" || last == "-h") && !slices.Contains(args, "--")
}
