package main

import (
	"agent-guard/internal/cli"
	"agent-guard/internal/shell"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// warn when output is piped into head or tail, which drops the rest before anyone has seen it. the call still runs:
// cost depends on the invocation, not the command name, so a static check cannot tell a cheap peek from a lost build log
// a tee to a file earlier in the same pipeline saves the full output, and head or tail on a file reads what was saved
func warnPipeHeadTail(h *hook) decision {
	// calls come in walk order, left to right, so a tee before the head in its pipeline has been seen by then
	saved := map[int]bool{}
	warn := false
	for _, c := range h.calls {
		if t := c.Program(); (t == "head" || t == "tail") && readsOutput(c) && !saved[c.Pipe] && !tailToEnd(c) {
			warn = true
		}
		if c.Program() == "tee" && c.Pipe != 0 && teeKeepsWriting(c) && slices.ContainsFunc(c.Streams(), func(w string) bool {
			return !strings.HasPrefix(w, "/dev/") && !strings.Contains(w, shell.Unknown)
		}) {
			saved[c.Pipe] = true
		}
	}
	if warn {
		return decision{context: []string{"head or tail dropped the rest of this pipeline's output, and nothing saved it. If you need the full output, rerun the command to a file (`cmd > <scratch>/out.log 2>&1`, or `cmd | tee <scratch>/out.log`) and read that, or use the command's own limit (`git log -n 1`, `nix build --print-out-paths`)."}}
	}
	return decision{}
}

// tailToEnd reports tail -n +N (or --lines +N), which prints from a line to the end, dropping nothing unseen
func tailToEnd(c shell.Call) bool {
	if c.Program() != "tail" {
		return false
	}
	v, m := c.Parsed().Value("-n", "--lines")
	return m == cli.Yes && strings.HasPrefix(v, "+")
}

// teeKeepsWriting reports a tee that keeps writing its file after a downstream reader closes the pipe:
// -p, or --output-error set to warn or warn-nopipe. a plain tee exits on the broken pipe and truncates
func teeKeepsWriting(c shell.Call) bool {
	p := c.Parsed()
	if p.Has("-p") == cli.Yes {
		return true
	}
	v, m := p.Value("--output-error")
	return m == cli.Yes && (v == "warn" || v == "warn-nopipe")
}

// readsOutput reports a head or tail that reads another command's output: from a pipe, a <(...) operand,
// or a < or <<< of a substitution. a file operand reads that file instead, and - names the pipe
func readsOutput(c shell.Call) bool {
	p := c.Parsed()
	ops := p.Operands
	// an abbreviated --lines or --bytes reads as a flag, so its count may be the first operand
	if p.Has("--lines", "--bytes") == cli.Maybe {
		ops = ops[min(1, len(ops)):]
	}
	if c.Piped && slices.Contains(ops, "-") {
		return true
	}
	if slices.ContainsFunc(ops, func(w string) bool { return w != "-" && w != shell.Unknown }) {
		return false
	}
	return c.Piped || slices.Contains(ops, shell.Unknown) || slices.ContainsFunc(c.Redirs, func(r shell.Redir) bool {
		return (r.Op == syntax.RdrIn || r.Op == syntax.WordHdoc) && strings.Contains(r.Word, shell.Unknown)
	})
}
