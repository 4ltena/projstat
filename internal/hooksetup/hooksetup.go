// Package hooksetup merges projstat's hook entries into ~/.claude/settings.json
// without destroying what is already there.
//
// The file is read as map[string]json.RawMessage and entries we do not own are
// written back byte for byte. Round-tripping through a typed struct would be
// simpler and wrong: real settings.json files carry keys the published schema
// does not describe (a conditional "if" on a git guard, for one), and those keys
// would vanish on marshal — silently disarming the user's own safeguards.
package hooksetup

import (
	"bytes"
	"encoding/json"
	"sort"
	"strings"
)

// CommandPrefix identifies the entries we own.
const CommandPrefix = "projstat hook"

type spec struct {
	event   string
	matcher string
	args    []string
}

func specs() []spec {
	return []spec{
		{event: "SessionStart", args: []string{"--event=SessionStart"}},
		{event: "UserPromptSubmit", args: []string{"--event=UserPromptSubmit"}},
		{event: "PreToolUse", args: []string{"--event=PreToolUse"}},
		{event: "PostToolUse", args: []string{"--event=PostToolUse"}},
		{event: "Notification", matcher: "permission_prompt", args: []string{"--event=Notification", "--mtype=permission_prompt"}},
		{event: "Notification", matcher: "idle_prompt", args: []string{"--event=Notification", "--mtype=idle_prompt"}},
		{event: "Notification", matcher: "agent_needs_input", args: []string{"--event=Notification", "--mtype=agent_needs_input"}},
		{event: "Notification", matcher: "elicitation_dialog", args: []string{"--event=Notification", "--mtype=elicitation_dialog"}},
		{event: "Stop", args: []string{"--event=Stop"}},
		{event: "StopFailure", args: []string{"--event=StopFailure"}},
		{event: "SessionEnd", args: []string{"--event=SessionEnd"}},
	}
}

// entry is only used to BUILD our own JSON. Foreign entries are never decoded
// into it.
type entry struct {
	Matcher string    `json:"matcher,omitempty"`
	Hooks   []command `json:"hooks"`
}

type command struct {
	Type    string   `json:"type"`
	Command string   `json:"command"`
	Args    []string `json:"args,omitempty"`
	Async   bool     `json:"async"`
	Timeout int      `json:"timeout"`
}

func (s spec) entry(exe string) entry {
	return entry{
		Matcher: s.matcher,
		Hooks: []command{{
			Type:    "command",
			Command: exe + " hook",
			Args:    s.args,
			Async:   true,
			Timeout: 5,
		}},
	}
}

// probe inspects a foreign entry just enough to tell whether it is ours. It is
// never re-marshalled back into the file.
type probe struct {
	Hooks []struct {
		Command string `json:"command"`
	} `json:"hooks"`
}

func isOurs(raw json.RawMessage) bool {
	var p probe
	if err := json.Unmarshal(raw, &p); err != nil {
		return false
	}
	for _, h := range p.Hooks {
		if strings.Contains(h.Command, CommandPrefix) {
			return true
		}
	}
	return false
}

// Merge adds our entries, replacing any previous copy of them and preserving
// everything else exactly as it was.
//
// The purge and the append are two separate passes on purpose. Several specs
// share one event key — Notification has four, one per matcher — and a single
// fused pass would call dropOurs on a list that already holds the entry the
// previous spec just appended. dropOurs cannot tell that entry from a stale one
// (both carry our command), so it would delete it, and only the last spec of
// each event would survive.
func Merge(existing []byte, exe string) ([]byte, error) {
	return rewrite(existing, func(hooks map[string]json.RawMessage) error {
		lists := map[string][]json.RawMessage{}
		for _, s := range specs() {
			if _, done := lists[s.event]; done {
				continue // this event was already purged of our entries
			}
			kept, err := dropOurs(hooks[s.event])
			if err != nil {
				return err
			}
			lists[s.event] = kept
		}
		for _, s := range specs() {
			raw, err := json.Marshal(s.entry(exe))
			if err != nil {
				return err
			}
			lists[s.event] = append(lists[s.event], raw)
		}
		for ev, list := range lists {
			merged, err := json.Marshal(list)
			if err != nil {
				return err
			}
			hooks[ev] = merged
		}
		return nil
	})
}

// Remove strips our entries and leaves every foreign entry untouched.
func Remove(existing []byte) ([]byte, error) {
	return rewrite(existing, func(hooks map[string]json.RawMessage) error {
		for ev, raw := range hooks {
			kept, err := dropOurs(raw)
			if err != nil {
				return err
			}
			if len(kept) == 0 {
				delete(hooks, ev)
				continue
			}
			merged, err := json.Marshal(kept)
			if err != nil {
				return err
			}
			hooks[ev] = merged
		}
		return nil
	})
}

// Installed counts our entries.
func Installed(b []byte) int {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(b, &top); err != nil {
		return 0
	}
	var hooks map[string]json.RawMessage
	if raw, ok := top["hooks"]; ok {
		if err := json.Unmarshal(raw, &hooks); err != nil {
			return 0
		}
	}
	n := 0
	for _, raw := range hooks {
		var list []json.RawMessage
		if err := json.Unmarshal(raw, &list); err != nil {
			continue
		}
		for _, e := range list {
			if isOurs(e) {
				n++
			}
		}
	}
	return n
}

// RegisteredCommands returns the distinct "command" string (e.g.
// "/path/to/projstat hook") of every entry we own across all events, per
// isOurs/CommandPrefix. The result is deduplicated and sorted: callers
// reporting on it (see `hooks status`) don't need to reimplement the entry
// walk, and more than one distinct command back means the registered entries
// disagree with each other about which binary to run.
func RegisteredCommands(b []byte) []string {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(b, &top); err != nil {
		return nil
	}
	var hooks map[string]json.RawMessage
	if raw, ok := top["hooks"]; ok {
		if err := json.Unmarshal(raw, &hooks); err != nil {
			return nil
		}
	}
	seen := map[string]bool{}
	var out []string
	for _, raw := range hooks {
		var list []json.RawMessage
		if err := json.Unmarshal(raw, &list); err != nil {
			continue
		}
		for _, e := range list {
			var p probe
			if err := json.Unmarshal(e, &p); err != nil {
				continue
			}
			for _, h := range p.Hooks {
				if !strings.Contains(h.Command, CommandPrefix) {
					continue
				}
				if !seen[h.Command] {
					seen[h.Command] = true
					out = append(out, h.Command)
				}
			}
		}
	}
	sort.Strings(out)
	return out
}

// DesiredJSON renders just our hooks block, for `hooks install --print`.
func DesiredJSON(exe string) ([]byte, error) {
	hooks := map[string][]entry{}
	for _, s := range specs() {
		hooks[s.event] = append(hooks[s.event], s.entry(exe))
	}
	return json.MarshalIndent(map[string]any{"hooks": hooks}, "", "  ")
}

func dropOurs(raw json.RawMessage) ([]json.RawMessage, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var list []json.RawMessage
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	kept := make([]json.RawMessage, 0, len(list))
	for _, e := range list {
		if isOurs(e) {
			continue
		}
		kept = append(kept, e) // byte-for-byte: unknown keys survive
	}
	return kept, nil
}

func rewrite(existing []byte, fn func(map[string]json.RawMessage) error) ([]byte, error) {
	top := map[string]json.RawMessage{}
	if len(bytes.TrimSpace(existing)) > 0 {
		if err := json.Unmarshal(existing, &top); err != nil {
			return nil, err
		}
	}
	hooks := map[string]json.RawMessage{}
	if raw, ok := top["hooks"]; ok {
		if err := json.Unmarshal(raw, &hooks); err != nil {
			return nil, err
		}
	}
	if err := fn(hooks); err != nil {
		return nil, err
	}
	if len(hooks) == 0 {
		delete(top, "hooks")
	} else {
		raw, err := json.Marshal(hooks)
		if err != nil {
			return nil, err
		}
		top["hooks"] = raw
	}
	out, err := json.MarshalIndent(top, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}
