// Package hookcmd accepts the JSON Claude Code writes to a hook's stdin and
// converts it into the record we persist.
//
// The Payload struct is a whitelist. Fields Claude Code adds in future versions
// are dropped on the floor, which is what we want: the store must never grow a
// conversation-derived field by accident.
package hookcmd

import (
	"encoding/json"
	"errors"
	"io"

	"github.com/4ltena/projstat/internal/event"
)

// maxInput bounds what we will read from stdin.
const maxInput = 1 << 20

// Payload holds the hook input fields we accept. Message and
// LastAssistantMessage are read into memory so the notification can show them,
// but ToEvent never copies them into the persisted record.
type Payload struct {
	HookEventName        string `json:"hook_event_name"`
	SessionID            string `json:"session_id"`
	PromptID             string `json:"prompt_id"`
	CWD                  string `json:"cwd"`
	Source               string `json:"source"` // SessionStart
	Reason               string `json:"reason"` // SessionEnd, StopFailure
	ToolName             string `json:"tool_name"`
	AgentID              string `json:"agent_id"`
	Message              string `json:"message"`                // Notification
	LastAssistantMessage string `json:"last_assistant_message"` // Stop
	TranscriptPath       string `json:"transcript_path"`
}

var errTooLarge = errors.New("hookcmd: input too large")

// Parse reads at most maxInput bytes of JSON from r.
func Parse(r io.Reader) (Payload, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxInput+1))
	if err != nil {
		return Payload{}, err
	}
	if len(b) > maxInput {
		return Payload{}, errTooLarge
	}
	var p Payload
	if err := json.Unmarshal(b, &p); err != nil {
		return Payload{}, err
	}
	return p, nil
}

// ToEvent converts p into the record we persist. It reports false when the
// event should not be recorded at all.
//
// evName comes from the --event flag rather than the payload: the flag is what
// settings.json registered, and trusting it keeps a malformed payload from
// writing a record under the wrong event name.
func ToEvent(p Payload, evName, mtype string, now int64, branch string) (event.Event, bool) {
	// Subagent-scoped events would flood the log. The main agent's own
	// PreToolUse for the Task tool stays open for the subagent's whole run, so
	// liveness is still detected without them.
	if p.AgentID != "" {
		return event.Event{}, false
	}
	if p.SessionID == "" || p.CWD == "" {
		return event.Event{}, false
	}
	return event.Event{
		V:      event.SchemaVersion,
		Ev:     evName,
		TS:     now,
		SID:    p.SessionID,
		PID:    p.PromptID,
		CWD:    p.CWD,
		Br:     branch,
		Src:    p.Source,
		Reason: p.Reason,
		Tool:   p.ToolName,
		MType:  mtype,
	}, true
}
