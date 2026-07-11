package event

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestMarshalLineEndsWithSingleNewline(t *testing.T) {
	b, err := MarshalLine(Event{V: SchemaVersion, Ev: EvStop, TS: 1752210123, SID: "abc", CWD: "/tmp/x"})
	if err != nil {
		t.Fatalf("MarshalLine: %v", err)
	}
	if !bytes.HasSuffix(b, []byte("\n")) {
		t.Fatalf("want trailing newline, got %q", b)
	}
	if bytes.Count(b, []byte("\n")) != 1 {
		t.Fatalf("want exactly one newline, got %d in %q", bytes.Count(b, []byte("\n")), b)
	}
	var back Event
	if err := json.Unmarshal(bytes.TrimSuffix(b, []byte("\n")), &back); err != nil {
		t.Fatalf("round trip: %v", err)
	}
	if back.Ev != EvStop || back.SID != "abc" || back.TS != 1752210123 {
		t.Fatalf("round trip mismatch: %+v", back)
	}
}

// 会話由来のデータが載る余地が無いことを型で保証する。
func TestEventHasNoConversationFields(t *testing.T) {
	b, _ := MarshalLine(Event{V: SchemaVersion, Ev: EvStop, TS: 1, SID: "s", CWD: "/c"})
	for _, banned := range []string{"message", "transcript", "prompt_text", "tool_input", "tool_response"} {
		if strings.Contains(string(b), banned) {
			t.Fatalf("event line must not contain %q: %s", banned, b)
		}
	}
}

func TestMarshalLineTruncatesOversizeFields(t *testing.T) {
	e := Event{V: SchemaVersion, Ev: EvStop, TS: 1, SID: "s", CWD: "/" + strings.Repeat("d", 8000)}
	b, err := MarshalLine(e)
	if err != nil {
		t.Fatalf("MarshalLine must truncate rather than fail: %v", err)
	}
	if len(b) > MaxLineBytes {
		t.Fatalf("line is %d bytes, want <= %d", len(b), MaxLineBytes)
	}
	if !bytes.HasSuffix(b, []byte("\n")) {
		t.Fatalf("truncated line must still end with newline: %q", b)
	}
	// 切り詰めても JSON として妥当であること
	var back Event
	if err := json.Unmarshal(bytes.TrimSuffix(b, []byte("\n")), &back); err != nil {
		t.Fatalf("truncated line must stay valid JSON: %v", err)
	}
}

// フックの中で回るコードなので、返らないことは非0終了より悪い。Claude Code は
// フックの完了を待つ。以前の実装は Ev を縮小対象にも最小レコードにも含めておらず、
// 巨大な Ev で永久に回った。
func TestMarshalLineTerminatesOnOversizeEventName(t *testing.T) {
	done := make(chan []byte, 1)
	go func() {
		b, err := MarshalLine(Event{V: SchemaVersion, Ev: strings.Repeat("E", 9000), TS: 1, SID: "s", CWD: "/w"})
		if err != nil {
			done <- nil
			return
		}
		done <- b
	}()
	select {
	case b := <-done:
		if b == nil {
			t.Fatal("MarshalLine returned an error instead of a clamped record")
		}
		if len(b) > MaxLineBytes {
			t.Fatalf("line is %d bytes, want <= %d", len(b), MaxLineBytes)
		}
		var back Event
		if err := json.Unmarshal(bytes.TrimSuffix(b, []byte("\n")), &back); err != nil {
			t.Fatalf("clamped line must stay valid JSON: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("MarshalLine did not return; a hook that never returns hangs Claude Code")
	}
}

// 縮小可能なフィールドがすべて巨大でも返ること。
func TestMarshalLineTerminatesWhenEverythingIsOversize(t *testing.T) {
	big := strings.Repeat("x", 5000)
	done := make(chan struct{})
	go func() {
		defer close(done)
		b, err := MarshalLine(Event{
			V: SchemaVersion, Ev: big, TS: 1, SID: big, PID: big,
			CWD: big, Br: big, Reason: big, Tool: big, MType: big,
		})
		if err == nil && len(b) > MaxLineBytes {
			t.Errorf("line is %d bytes, want <= %d", len(b), MaxLineBytes)
		}
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("MarshalLine did not return")
	}
}
