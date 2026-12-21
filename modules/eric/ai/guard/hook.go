package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"agent-guard/internal/shell"
	"agent-guard/internal/workspace"
)

type hook struct {
	harness   harness
	toolName  string
	toolInput map[string]json.RawMessage
	rawInput  json.RawMessage
	command   string
	calls     []shell.Call
	cwd       string
	// only Claude sends a transcript
	transcript string
	// programs, calls, and writes derive from command, and forget drops them
	programs map[string]bool
	// nil until written() first runs, then never nil
	writes []write
	// by directory and arguments
	dryRuns map[string]dryRun
}

func newHook(from harness, raw []byte) (*hook, error) {
	var in struct {
		ToolName       string          `json:"tool_name"`
		Cwd            string          `json:"cwd"`
		TranscriptPath string          `json:"transcript_path"`
		AgentID        string          `json:"agent_id"`
		ToolInput      json.RawMessage `json:"tool_input"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, err
	}
	h := &hook{harness: from, toolName: in.ToolName, rawInput: in.ToolInput, cwd: in.Cwd, transcript: in.TranscriptPath,
		programs: map[string]bool{}}
	// in a subagent, transcript_path is the main session's transcript.
	// the subagent's own is <session>/subagents/agent-<id>.jsonl beside it
	if in.AgentID != "" && strings.HasSuffix(h.transcript, ".jsonl") {
		h.transcript = strings.TrimSuffix(h.transcript, ".jsonl") + "/subagents/agent-" + strings.TrimPrefix(in.AgentID, "agent-") + ".jsonl"
	}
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

// missing is what the event lacks that its tool always sends, or ""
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

func (h *hook) str(key string) string {
	var s string
	_ = json.Unmarshal(h.toolInput[key], &s)
	return s
}

func (h *hook) added() []string { return h.texts("content", "new_string") }

func (h *hook) removed() []string { return h.texts("old_string") }

func (h *hook) texts(keys ...string) []string {
	var out []string
	h.rewrite(func(s string) string { out = append(out, s); return s }, keys...)
	return out
}

// rewrite applies f to each string field named by keys, at the top of tool_input and in each of pi's edits,
// and returns those fields re-encoded for a tool-input update
func (h *hook) rewrite(f func(string) string, keys ...string) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	apply := func(fields map[string]json.RawMessage, into map[string]json.RawMessage) {
		for _, k := range keys {
			var s string
			if raw, ok := fields[k]; ok && json.Unmarshal(raw, &s) == nil {
				into[k], _ = json.Marshal(f(s))
			}
		}
	}
	apply(h.toolInput, out)
	if raw, ok := h.toolInput["edits"]; ok {
		var edits []map[string]json.RawMessage
		if json.Unmarshal(raw, &edits) == nil {
			for _, e := range edits {
				apply(e, e)
			}
			out["edits"], _ = json.Marshal(edits)
		}
	}
	return out
}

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

// a rewritten command is judged on a copy of the hook, which forgets the first command's
func (h *hook) forget() { h.calls, h.programs, h.writes = nil, map[string]bool{}, nil }

func (h *hook) runs(programs ...string) bool {
	return slices.ContainsFunc(programs, func(p string) bool { return h.programs[p] })
}

func (h *hook) anyCall(f func(shell.Call) bool) bool { return slices.ContainsFunc(h.calls, f) }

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

type write struct {
	shell.Target
	// a copy into a folder lands under each source's name
	paths     []string
	placement placement
}

// whether the guard can tell where a write lands
type placement int

const (
	placed placement = iota
	// a path built from a value the guard cannot know
	fromValue
	// a relative path after a cd the guard cannot follow
	fromCd
)

// report is the path to name in a deny: the word as written when it matches, else the first resolved path that
// matches, such as a redirect target's empty-var reading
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

// fd duplicates and devices are not files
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
			// cleaned, so /dev/.. names the folder it climbs to
			if t.Word == "" || strings.HasPrefix(filepath.Clean(t.Word), "/dev/") || strings.HasPrefix(t.Word, "&") {
				continue
			}
			w := write{Target: t}
			if len(c.Dirs()) == 0 && !absolute(t.Word) {
				w.placement = fromCd
			}
			for _, alt := range t.Alts {
				w.paths = append(w.paths, h.paths(c, alt)...)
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
			if w.placement == placed && len(w.paths) == 0 {
				w.placement = fromValue
			}
			if w.placement != placed && h.inScratchDir(c, t) {
				w.placement = placed
			}
			out = append(out, w)
		}
	}
	h.writes = out
	return out
}

// fileStem matches a value with only a suffix after it, such as $f.txt, which names a file and not a whole path
var fileStem = regexp.MustCompile(`^\$(\(\.\.\.\)|\(\(0\)\)|\w+)\.\w[\w.-]*$`)

// .eric/scratch is untracked, so a write there is safe even when its path holds a value the guard cannot see.
// the part of the path before that value says where the write lands
func (h *hook) inScratchDir(c shell.Call, t shell.Target) bool {
	// an interpreter's words are the strings in its code, which may not be paths at all
	if slices.Contains(strings.Split(t.Word, "/"), "..") || shell.Interpreter(c.Program()) != "" {
		return false
	}
	known := t.Word
	if i := strings.Index(strings.TrimPrefix(known, "$HOME"), "$"); i >= 0 {
		known = known[:len(known)-len(strings.TrimPrefix(known, "$HOME"))+i]
	}
	// a value that starts the path may be a whole path by itself
	if known == "" && !t.SafeName && !fileStem.MatchString(t.Word) {
		return false
	}
	parent := known[:strings.LastIndex(known, "/")+1]
	// a bare file name sits in the directory the call runs in, known only when the guard followed every cd
	if parent == "" {
		if len(c.Dirs()) == 0 {
			return false
		}
		parent = "./"
	}
	dirs := h.paths(c, parent)
	return len(dirs) > 0 && !slices.ContainsFunc(dirs, func(p string) bool { return !workspace.InTree(p, ".eric/scratch") })
}

// sourceNames is the name each file a copy source names lands under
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

// first reports a note whose marker the transcript lacks. only Claude sends a transcript, so under the other harnesses
// a note is never shown. read is false when the transcript cannot be read, which shows the note every time
func (h *hook) firstShown(marker string) (first, read bool) {
	if h.harness != harnessClaude || h.transcript == "" {
		return false, true
	}
	seen, err := os.ReadFile(h.transcript)
	return err != nil || !bytes.Contains(seen, []byte(marker)), err == nil
}

func (h *hook) interpreterCalls() []shell.Call {
	return slices.DeleteFunc(slices.Clone(h.calls), func(c shell.Call) bool { return shell.Interpreter(c.Program()) == "" })
}
