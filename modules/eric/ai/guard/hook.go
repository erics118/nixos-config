package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"agent-guard/internal/shell"
	"agent-guard/internal/workspace"
)

// hook is one tool call as the harness reports it
type hook struct {
	harness   string
	toolName  string
	toolInput map[string]json.RawMessage
	rawInput  json.RawMessage
	command   string
	calls     []shell.Call
	// cwd is where the harness runs the command
	cwd string
	// transcript is the session's transcript file, which only Claude sends
	transcript string
	// programs is what the parsed calls run. it, calls, and writes derive from command, and forget drops them
	programs map[string]bool
	// writes is written()'s answer for the parsed calls: nil until written() first runs, then never nil
	writes []write
	// dryRuns caches just's dry runs by directory and arguments
	dryRuns map[string]dryRun
}

func newHook(harness string, raw []byte) (*hook, error) {
	var in struct {
		ToolName       string          `json:"tool_name"`
		Cwd            string          `json:"cwd"`
		TranscriptPath string          `json:"transcript_path"`
		ToolInput      json.RawMessage `json:"tool_input"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	h := &hook{harness: harness, toolName: in.ToolName, rawInput: in.ToolInput, cwd: in.Cwd, transcript: in.TranscriptPath,
		programs: map[string]bool{}}
	if len(in.ToolInput) > 0 && string(in.ToolInput) != "null" {
		if err := json.Unmarshal(in.ToolInput, &h.toolInput); err != nil {
			return nil, err
		}
	}
	h.command = h.str("command")
	if h.cwd == "" {
		h.cwd, _ = os.Getwd()
	}
	return h, nil
}

// missing is what the event lacks that its tool always sends, or "": a tool name, a Bash command,
// a Monitor command or the ws socket its other form watches, and a file tool's file_path
func (h *hook) missing() string {
	isString := func(key string) bool {
		var s string
		raw, ok := h.toolInput[key]
		return ok && string(raw) != "null" && json.Unmarshal(raw, &s) == nil
	}
	switch h.toolName {
	case "":
		return "tool name"
	case "Bash":
		if !isString("command") {
			return "command"
		}
	case "Monitor":
		if !isString("command") && h.toolInput["ws"] == nil {
			return "command or ws socket"
		}
	case "Read", "Write", "Edit":
		if !isString("file_path") {
			return "file_path"
		}
	}
	return ""
}

// str is a string field of tool_input, or ""
func (h *hook) str(key string) string {
	var s string
	_ = json.Unmarshal(h.toolInput[key], &s)
	return s
}

// edit is the text a Write or an Edit carries. pi sends its edits as a list
type edit struct {
	Content   *string `json:"content"`
	NewString *string `json:"new_string"`
	OldString *string `json:"old_string"`
	Edits     []struct {
		NewString *string `json:"new_string"`
		OldString *string `json:"old_string"`
	} `json:"edits"`
}

func (h *hook) edit() edit {
	var e edit
	_ = json.Unmarshal(h.rawInput, &e)
	return e
}

// added is each text the call writes: a Write's content, an Edit's new_string, or each of pi's edits
func (e edit) added() []string {
	out := deref(e.Content, e.NewString)
	for _, ed := range e.Edits {
		out = append(out, deref(ed.NewString)...)
	}
	return out
}

// removed is each text the call replaces
func (e edit) removed() []string {
	out := deref(e.OldString)
	for _, ed := range e.Edits {
		out = append(out, deref(ed.OldString)...)
	}
	return out
}

func deref(ps ...*string) []string {
	var out []string
	for _, p := range ps {
		if p != nil {
			out = append(out, *p)
		}
	}
	return out
}

// parse reads the command's calls and the programs they run
func (h *hook) parse() error {
	calls, err := shell.Parse(h.command, h.cwd)
	if err != nil {
		return err
	}
	h.forget()
	h.calls = calls
	for _, c := range calls {
		h.programs[c.Program()] = true
	}
	return nil
}

// forget drops what derives from the command: its calls, the programs they run, and what they write.
// a rewritten command is judged on a copy of the hook, which forgets the first command's
func (h *hook) forget() { h.calls, h.programs, h.writes = nil, map[string]bool{}, nil }

// runs reports a call in the command that runs any of programs
func (h *hook) runs(programs ...string) bool {
	return slices.ContainsFunc(programs, func(p string) bool { return h.programs[p] })
}

func (h *hook) anyCall(f func(shell.Call) bool) bool { return slices.ContainsFunc(h.calls, f) }

// paths is path p as call c may see it: from its dir, or each directory a branch could have left.
// a call whose dir the guard cannot tell at all falls back to the harness cwd
func (h *hook) paths(c shell.Call, p string) []string {
	dirs := c.Dirs()
	if len(dirs) == 0 {
		dirs = []string{h.cwd}
	}
	var out []string
	for _, d := range dirs {
		if r := shell.ResolveIn(d, p); r != "" {
			out = append(out, r)
		}
	}
	return out
}

func absolute(p string) bool {
	return strings.HasPrefix(p, "/") || strings.HasPrefix(p, "~") || strings.HasPrefix(p, "$HOME")
}

// a write is a target resolved to where it may land
type write struct {
	shell.Target
	// paths is everywhere the target may land. a copy into a folder lands under each source's name
	paths []string
	// unresolved marks a target the guard cannot place: a relative path after a cd it cannot follow,
	// or a path built from a value it cannot know
	unresolved bool
	// fromCd marks a relative path after a cd the guard cannot follow, not a path built from a value it cannot know
	fromCd bool
}

// report is the path to name in a deny: the word as written when it itself matches (a direct write, so the
// message stays the path the user typed), else the first resolved path that matches (such as the empty-var
// world of a redirect target, which word does not show)
func (w write) report(match func(string) bool) string {
	if match(w.Word) {
		return w.Word
	}
	for _, p := range w.paths {
		if match(p) {
			return p
		}
	}
	return w.Word
}

// written lists what every call writes, or the file a Write or Edit writes. fd duplicates and devices are not files
func (h *hook) written() []write {
	if f := h.str("file_path"); f != "" {
		return []write{{Target: shell.Target{Word: f}, paths: []string{f}}}
	}
	if h.writes != nil {
		return h.writes
	}
	out := []write{}
	for _, c := range h.calls {
		for _, t := range c.Targets() {
			if t.Word == "" || strings.HasPrefix(t.Word, "/dev/") || strings.HasPrefix(t.Word, "&") {
				continue
			}
			w := write{Target: t, fromCd: len(c.Dirs()) == 0 && !absolute(t.Word)}
			w.unresolved = w.fromCd
			// the empty-var (cd-failed) world of a redirect target lands on its own paths, checked alongside word
			if t.Alt != "" {
				w.paths = append(w.paths, h.paths(c, t.Alt)...)
			}
			for _, p := range h.paths(c, t.Word) {
				if len(t.Into) == 0 || !(t.Folder || workspace.IsDir(p) || strings.HasSuffix(t.Word, "/")) {
					w.paths = append(w.paths, p)
					continue
				}
				for _, s := range t.Into {
					for _, name := range h.sourceNames(c, s) {
						w.paths = append(w.paths, filepath.Join(p, name))
					}
				}
			}
			w.unresolved = w.unresolved || len(w.paths) == 0
			if w.unresolved && h.inScratchDir(c, t.Word) {
				w.unresolved = false
			}
			out = append(out, w)
		}
	}
	h.writes = out
	return out
}

// inScratchDir reports whether word's parent directory resolves to a path inside a .eric/scratch tree.
// that tree is untracked, so a write there is safe even when the file name is built from a value the guard cannot see
func (h *hook) inScratchDir(c shell.Call, word string) bool {
	// a bare file name sits in the directory the call runs in, known only when the guard followed every cd
	i := strings.LastIndex(word, "/")
	if i < 0 && len(c.Dirs()) == 0 {
		return false
	}
	parent := word[:i+1]
	if i < 0 {
		parent = "./"
	}
	return slices.ContainsFunc(h.paths(c, parent), func(p string) bool { return workspace.InTree(p, ".eric/scratch") })
}

// sourceNames is the name each file a copy source names lands under: its own, or each match of a glob
func (h *hook) sourceNames(c shell.Call, s string) []string {
	s = strings.TrimRight(s, "/")
	var out []string
	if strings.ContainsAny(s, "*?[") {
		for _, p := range h.paths(c, s) {
			matches, _ := filepath.Glob(p)
			for _, m := range matches {
				out = append(out, filepath.Base(m))
			}
		}
	}
	if len(out) == 0 {
		out = []string{shell.Base(s)}
	}
	return out
}

// shownBefore reports a marker already in the session's transcript, which means its note was shown
func (h *hook) shownBefore(marker string) bool {
	seen, err := os.ReadFile(h.transcript)
	return err == nil && bytes.Contains(seen, []byte(marker))
}

// interpreterCalls is each call that runs python, node, ruby, or perl, as its command or behind a runner like uv run
func (h *hook) interpreterCalls() []shell.Call {
	return slices.DeleteFunc(slices.Clone(h.calls), func(c shell.Call) bool { return shell.Interpreter(c.Program()) == "" })
}
