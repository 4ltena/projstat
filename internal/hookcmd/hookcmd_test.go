package hookcmd

import (
	"strings"
	"testing"

	"github.com/4ltena/projstat/internal/event"
)

func TestParseAcceptsRealStopPayload(t *testing.T) {
	in := `{
	  "session_id":"abc123",
	  "prompt_id":"550e8400-e29b-41d4-a716-446655440000",
	  "transcript_path":"/home/u/.claude/projects/x/t.jsonl",
	  "cwd":"/Users/kn/File/projects/Webs/foo",
	  "permission_mode":"default",
	  "hook_event_name":"Stop",
	  "last_assistant_message":"変更をまとめました。"
	}`
	p, err := Parse(strings.NewReader(in))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if p.SessionID != "abc123" || p.CWD != "/Users/kn/File/projects/Webs/foo" {
		t.Fatalf("bad payload: %+v", p)
	}
	if p.LastAssistantMessage != "変更をまとめました。" {
		t.Fatalf("notification body needs the assistant message in memory: %+v", p)
	}
}

func TestToEventDropsSubagentEvents(t *testing.T) {
	p := Payload{HookEventName: event.EvPreToolUse, SessionID: "s", CWD: "/w", AgentID: "subagent-1"}
	if _, ok := ToEvent(p, event.EvPreToolUse, "", 1, ""); ok {
		t.Fatal("events carrying agent_id must be dropped; they flood the log and break liveness")
	}
}

func TestToEventNeverCarriesConversationText(t *testing.T) {
	p := Payload{
		HookEventName:        event.EvStop,
		SessionID:            "s",
		CWD:                  "/w",
		LastAssistantMessage: "秘密の本文",
		Message:              "permission needed for Bash",
		TranscriptPath:       "/home/u/.claude/t.jsonl",
	}
	e, ok := ToEvent(p, event.EvStop, "", 1752210123, "main")
	if !ok {
		t.Fatal("ToEvent should accept a main-agent Stop")
	}
	line, err := event.MarshalLine(e)
	if err != nil {
		t.Fatal(err)
	}
	for _, banned := range []string{"秘密の本文", "permission needed", ".claude/t.jsonl"} {
		if strings.Contains(string(line), banned) {
			t.Fatalf("conversation data leaked into the event line: %s", line)
		}
	}
	if e.Br != "main" || e.SID != "s" || e.TS != 1752210123 {
		t.Fatalf("bad event: %+v", e)
	}
}

func TestToEventKeepsNotificationMatcherType(t *testing.T) {
	p := Payload{HookEventName: event.EvNotification, SessionID: "s", CWD: "/w"}
	e, ok := ToEvent(p, event.EvNotification, "permission_prompt", 1, "")
	if !ok || e.MType != "permission_prompt" {
		t.Fatalf("matcher type must survive: %+v ok=%v", e, ok)
	}
}

func TestParseRejectsOversizeInput(t *testing.T) {
	if _, err := Parse(strings.NewReader(strings.Repeat("x", 2<<20))); err == nil {
		t.Fatal("Parse must not read unbounded input")
	}
}
