package main

import (
	"agent-guard/internal/cli"
	"agent-guard/internal/shell"
)

// the options, by tool, that run a command or write a file. a short one also counts inside a cluster, as -Hx or -mo
var execOpts = map[string][]string{
	"fd":   {"-x", "-X", "--exec", "--exec-batch"},
	"rg":   {"--pre", "--hostname-bin"},
	"sort": {"-o", "--output", "--compress-program"},
	"tree": {"-o"},
}

// block the flags that turn a read-only tool the agents' allowlists approve into a writer or a launcher, which would
// then run with no prompt: execOpts, uniq with an output file, git diff, log, or show --output, and git grep -O.
// the command after fd -x is its own call, which every check reads, so only an fd -x the walk cannot split is left here
func blockExecFlags(h *hook) decision {
	if h.anyCall(execFlag) {
		return deny("fd --exec=cmd or words after its \\;, rg --pre or --hostname-bin, sort -o or --compress-program, tree -o, uniq with an output file, git diff/log/show --output, and git grep -O run a command or write a file, which their read-only approval does not cover. Run the command or the write as its own step, and put fd -x cmd last.")
	}
	return decision{}
}

func execFlag(c shell.Call) bool {
	t := c.Program()
	if t == "uniq" {
		return len(c.Parsed().Operands) > 1
	}
	if flags, ok := execOpts[t]; ok {
		return c.Parsed().Has(flags...).Possible()
	}
	r, ok := c.Git()
	if ok && r.Is("git", "grep") != cli.No && r.Has("-O", "--open-files-in-pager").Possible() {
		return true
	}
	_, m := shell.GitOutput(r)
	return ok && m.Possible()
}
