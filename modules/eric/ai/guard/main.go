package main

import (
	"agent-guard/internal/shell"
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// spelled as the harnesses' permissionDecision. denied and asked are participles,
// since deny and ask name the functions that build those decisions
type verdict string

const (
	allow  verdict = ""
	denied verdict = "deny"
	asked  verdict = "ask"
)

type harness string

const (
	harnessClaude harness = "claude"
	harnessCodex  harness = "codex"
	harnessPi     harness = "pi"
)

// a decision with no verdict, no command, and no context lets the call through
type decision struct {
	kind    verdict
	reason  string
	command *string
	// updatedInput: fields of the tool input to override
	updated map[string]json.RawMessage
	// additionalContext: a warning that lets the call run. several checks' contexts accumulate
	context []string
	// unapplied is the deny reason when the harness cannot apply updated
	unapplied string
}

func deny(reason string) decision { return decision{kind: denied, reason: reason} }
func ask(reason string) decision  { return decision{kind: asked, reason: reason} }

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 1 && args[0] == "checks" {
		for _, c := range preChecks {
			fmt.Fprintln(stdout, c.name)
		}
		for _, c := range postChecks {
			fmt.Fprintln(stdout, c.name)
		}
		return 0
	}
	if len(args) == 2 && args[0] == "tools" && (args[1] == "pre" || args[1] == "post") {
		tools := toolsOf(preChecks)
		if args[1] == "post" {
			tools = toolsOf(postChecks)
		}
		for _, t := range tools {
			fmt.Fprintln(stdout, t)
		}
		return 0
	}
	if len(args) < 2 || (args[0] != "pre" && args[0] != "post") {
		fmt.Fprintln(stderr, "usage: agent-guard pre|post claude|codex|pi [check...], agent-guard checks, or agent-guard tools pre|post")
		return 2
	}
	event, from, names := args[0], harness(args[1]), args[2:]
	if !slices.Contains([]harness{harnessClaude, harnessCodex, harnessPi}, from) {
		return failClosed(event, stdout, stderr, fmt.Sprintf("The guard does not know the harness %q, so the call was not checked.", from))
	}
	raw, err := io.ReadAll(stdin)
	if err != nil {
		return failClosed(event, stdout, stderr, fmt.Sprintf("The guard could not read the hook event: %v, so the call was not checked.", err))
	}
	h, err := newHook(from, raw)
	if err != nil {
		return failClosed(event, stdout, stderr, fmt.Sprintf("The guard could not parse the hook event: %v, so the call was not checked.", err))
	}
	// a harness always sends these. a run that names its checks, as the tests do, picks no checks by tool
	if m := h.missing(); m != "" && len(names) == 0 {
		return failClosed(event, stdout, stderr, fmt.Sprintf("The hook event has no %s, so the call was not checked.", m))
	}
	if event == "post" {
		checks, missing := pick(postChecks, h.toolName, names)
		if missing != "" {
			fmt.Fprintf(stderr, "The guard check %s does not exist.\n", missing)
			return 1
		}
		return runPost(h, checks, stderr)
	}
	checks, missing := pick(preChecks, h.toolName, names)
	if missing != "" {
		writeDecision(stdout, h, deny(fmt.Sprintf("The guard check %s does not exist, so the command was not checked.", missing)))
		return 0
	}
	if len(checks) == 0 {
		return 0
	}
	d := runPre(h, checks)
	if d.kind == allow && d.command == nil && len(d.updated) == 0 && len(d.context) == 0 {
		return 0
	}
	writeDecision(stdout, h, d)
	return 0
}

// a pre hook denies. a post hook already ran its tool, so it only reports
func failClosed(event string, stdout, stderr io.Writer, reason string) int {
	if event == "post" {
		fmt.Fprintln(stderr, reason)
		return 1
	}
	writeDecision(stdout, nil, deny(reason))
	return 0
}

// runPre combines the checks, then judges a rewritten command again, since the rewrite is what runs
func runPre(h *hook, checks []preCheck) decision {
	out := checkOnce(h, checks)
	if out.kind == denied || out.command == nil || *out.command == h.command {
		return out
	}
	// the copy forgets the first command, even when the rewrite is empty and is not parsed
	again := *h
	again.command = *out.command
	again.forget()
	second := checkOnce(&again, checks)
	if second.kind == denied {
		return second
	}
	// the rewrite is still what runs, so an ask from the second pass carries it
	if second.kind == asked && out.kind == allow {
		out.kind, out.reason = asked, second.reason
	}
	return out
}

// checkOnce combines the checks. a deny wins at once, the first ask wins over later ones, and the last rewrite wins
func checkOnce(h *hook, checks []preCheck) decision {
	if h.command != "" {
		var err error
		if panicked := safely(func() { err = h.parse() }); panicked != nil {
			err = panicked
		}
		if err != nil {
			return deny(fmt.Sprintf("The guard hooks could not parse this command, so they could not check it: %v. Rewrite it in plain bash syntax.", err))
		}
		if i := slices.IndexFunc(h.calls, func(c shell.Call) bool {
			return c.Hidden != "" && (!shell.OnlyUnclear(c.Hidden) || h.risky())
		}); i >= 0 {
			return deny(strings.TrimSpace(h.calls[i].Hidden + " " + h.calls[i].Detail))
		}
	}
	var out decision
	for _, c := range checks {
		name := c.name
		var d decision
		if err := safely(func() { d = c.run(h) }); err != nil {
			return deny(fmt.Sprintf("The guard check %s failed: %v, so the command was not checked.", name, err))
		}
		switch d.kind {
		case denied:
			if d.reason == "" {
				d.reason = name + " blocked this."
			}
			return d
		case asked:
			if out.kind == allow {
				out.kind, out.reason = asked, d.reason
				if out.reason == "" {
					out.reason = name + " asks for approval."
				}
			}
		}
		if d.command != nil {
			out.command = d.command
		}
		for k, v := range d.updated {
			if out.updated == nil {
				out.updated = map[string]json.RawMessage{}
			}
			out.updated[k] = v
		}
		if d.unapplied != "" {
			out.unapplied = d.unapplied
		}
		out.context = append(out.context, d.context...)
	}
	return shape(h.harness, out)
}

// shape fits a decision to what the harness can do. claude does all of it. codex runs an ask as allow and
// applies a rewrite only with an allow, so an ask denies and rewrites drop. pi applies only a command rewrite.
// a rewrite of tool input other than the command, which codex and pi cannot apply, denies instead
func shape(from harness, d decision) decision {
	if from == harnessClaude {
		return d
	}
	if len(d.updated) > 0 {
		return deny(cmp.Or(d.unapplied, "A guard check rewrote this call's input, which this harness cannot apply."))
	}
	if from == harnessCodex {
		if d.kind == asked {
			return deny(d.reason + " Codex cannot ask for approval, so this was denied. Tell the user what to run.")
		}
		d.command = nil
	}
	return d
}

// safely runs f and turns a panic into an error, so one broken check fails closed instead of crashing the hook
func safely(f func()) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	f()
	return nil
}

// a post check warns the model with stderr and exit 2. the tool already ran, so nothing blocks
func runPost(h *hook, checks []postCheck, stderr io.Writer) int {
	rc := 0
	for _, c := range checks {
		var msg string
		if err := safely(func() { msg = c.run(h) }); err != nil {
			fmt.Fprintf(stderr, "The guard check %s failed: %v.\n", c.name, err)
			rc = 1
			continue
		}
		if msg != "" {
			fmt.Fprint(stderr, msg)
			rc = 2
		}
	}
	return rc
}

func writeDecision(w io.Writer, h *hook, d decision) {
	type specific struct {
		HookEventName            string                     `json:"hookEventName"`
		PermissionDecision       string                     `json:"permissionDecision,omitempty"`
		PermissionDecisionReason string                     `json:"permissionDecisionReason,omitempty"`
		UpdatedInput             map[string]json.RawMessage `json:"updatedInput,omitempty"`
		AdditionalContext        string                     `json:"additionalContext,omitempty"`
	}
	s := specific{HookEventName: "PreToolUse", PermissionDecision: string(d.kind), PermissionDecisionReason: d.reason}
	if len(d.context) > 0 {
		s.AdditionalContext = strings.Join(d.context, "\n")
	}
	if (d.command != nil || len(d.updated) > 0) && h != nil {
		s.UpdatedInput = map[string]json.RawMessage{}
		maps.Copy(s.UpdatedInput, h.toolInput)
		if d.command != nil {
			cmd, _ := json.Marshal(*d.command)
			s.UpdatedInput["command"] = cmd
		}
		maps.Copy(s.UpdatedInput, d.updated)
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(struct {
		HookSpecificOutput specific `json:"hookSpecificOutput"`
	}{s})
}
