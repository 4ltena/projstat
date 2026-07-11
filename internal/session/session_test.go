package session

import (
	"testing"

	"github.com/4ltena/projstat/internal/event"
)

func e(ev string, ts int64, sid string, opts ...func(*event.Event)) event.Event {
	x := event.Event{V: 1, Ev: ev, TS: ts, SID: sid, CWD: "/w/" + sid}
	for _, o := range opts {
		o(&x)
	}
	return x
}
func pid(s string) func(*event.Event)    { return func(x *event.Event) { x.PID = s } }
func src(s string) func(*event.Event)    { return func(x *event.Event) { x.Src = s } }
func reason(s string) func(*event.Event) { return func(x *event.Event) { x.Reason = s } }
func tool(s string) func(*event.Event)   { return func(x *event.Event) { x.Tool = s } }
func mtype(s string) func(*event.Event)  { return func(x *event.Event) { x.MType = s } }

func only(t *testing.T, got []Session) Session {
	t.Helper()
	if len(got) != 1 {
		t.Fatalf("want exactly 1 session, got %d: %+v", len(got), got)
	}
	return got[0]
}

func TestDerive(t *testing.T) {
	const now = 10_000

	cases := []struct {
		name        string
		evs         []event.Event
		wantStatus  Status
		wantTurnSec int64
		wantBlocked string
	}{
		{
			name: "prompt submitted, no stop yet",
			evs: []event.Event{
				e(event.EvSessionStart, 9900, "s", src("startup")),
				e(event.EvUserPromptSubmit, 9950, "s", pid("p1")),
			},
			wantStatus: Running,
		},
		{
			name: "stop closes the turn and records how long the user waited",
			evs: []event.Event{
				e(event.EvUserPromptSubmit, 9800, "s", pid("p1")),
				e(event.EvStop, 9950, "s", pid("p1")),
			},
			wantStatus:  Waiting,
			wantTurnSec: 150,
		},
		{
			name: "repeated stops for one prompt take the last one",
			evs: []event.Event{
				e(event.EvUserPromptSubmit, 9800, "s", pid("p1")),
				e(event.EvStop, 9900, "s", pid("p1")),
				e(event.EvStop, 9950, "s", pid("p1")),
			},
			wantStatus:  Waiting,
			wantTurnSec: 150,
		},
		{
			name: "permission prompt blocks",
			evs: []event.Event{
				e(event.EvUserPromptSubmit, 9800, "s", pid("p1")),
				e(event.EvNotification, 9900, "s", mtype("permission_prompt")),
			},
			wantStatus:  Blocked,
			wantBlocked: "permission_prompt",
		},
		{
			name: "a stop after the permission prompt clears the block",
			evs: []event.Event{
				e(event.EvUserPromptSubmit, 9800, "s", pid("p1")),
				e(event.EvNotification, 9850, "s", mtype("permission_prompt")),
				e(event.EvStop, 9900, "s", pid("p1")),
			},
			wantStatus:  Waiting,
			wantTurnSec: 100,
		},
		{
			name: "api error ends the turn as failed",
			evs: []event.Event{
				e(event.EvUserPromptSubmit, 9800, "s", pid("p1")),
				e(event.EvStopFailure, 9900, "s", reason("rate_limit")),
			},
			wantStatus: Failed,
		},
		{
			name: "an interrupted turn goes unknown, it does not stick on running",
			evs: []event.Event{
				e(event.EvUserPromptSubmit, 1000, "s", pid("p1")),
			},
			wantStatus: Unknown,
		},
		{
			name: "a long-running tool is not stale",
			evs: []event.Event{
				e(event.EvUserPromptSubmit, 1000, "s", pid("p1")),
				e(event.EvPreToolUse, 1010, "s", tool("Bash")),
			},
			wantStatus: Running,
		},
		{
			name: "a finished tool no longer protects a silent session",
			evs: []event.Event{
				e(event.EvUserPromptSubmit, 1000, "s", pid("p1")),
				e(event.EvPreToolUse, 1010, "s", tool("Bash")),
				e(event.EvPostToolUse, 1020, "s", tool("Bash")),
			},
			wantStatus: Unknown,
		},
		{
			name: "clear is not the end of a session",
			evs: []event.Event{
				e(event.EvUserPromptSubmit, 9800, "s", pid("p1")),
				e(event.EvStop, 9850, "s", pid("p1")),
				e(event.EvSessionEnd, 9900, "s", reason("clear")),
			},
			wantStatus: Idle,
		},
		{
			name: "compact does not restart the session",
			evs: []event.Event{
				e(event.EvSessionStart, 9700, "s", src("startup")),
				e(event.EvUserPromptSubmit, 9800, "s", pid("p1")),
				e(event.EvSessionStart, 9850, "s", src("compact")),
			},
			wantStatus: Running,
		},
		{
			name: "events out of order still fold correctly",
			evs: []event.Event{
				e(event.EvStop, 9950, "s", pid("p1")),
				e(event.EvUserPromptSubmit, 9800, "s", pid("p1")),
			},
			wantStatus:  Waiting,
			wantTurnSec: 150,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := only(t, Derive(c.evs, now))
			if got.Status != c.wantStatus {
				t.Fatalf("status = %q, want %q", got.Status, c.wantStatus)
			}
			if c.wantTurnSec != 0 && got.TurnSeconds != c.wantTurnSec {
				t.Fatalf("turn = %ds, want %ds", got.TurnSeconds, c.wantTurnSec)
			}
			if c.wantBlocked != "" && got.BlockedOn != c.wantBlocked {
				t.Fatalf("blockedOn = %q, want %q", got.BlockedOn, c.wantBlocked)
			}
		})
	}
}

func TestDeriveDropsRealSessionEnd(t *testing.T) {
	evs := []event.Event{
		e(event.EvSessionStart, 9800, "s", src("startup")),
		e(event.EvSessionEnd, 9900, "s", reason("logout")),
	}
	if got := Derive(evs, 10_000); len(got) != 0 {
		t.Fatalf("a logged-out session must leave the board: %+v", got)
	}
}

func TestDeriveGarbageCollectsAncientSessions(t *testing.T) {
	evs := []event.Event{e(event.EvStop, 1, "old", pid("p"))}
	if got := Derive(evs, 1+GCSeconds+1); len(got) != 0 {
		t.Fatalf("a session untouched for over 12h must be dropped: %+v", got)
	}
}

func TestDeriveSortsByUrgency(t *testing.T) {
	const now = 10_000
	evs := []event.Event{
		e(event.EvUserPromptSubmit, 9900, "running", pid("p")),
		e(event.EvUserPromptSubmit, 9800, "blocked", pid("p")),
		e(event.EvNotification, 9850, "blocked", mtype("permission_prompt")),
		e(event.EvUserPromptSubmit, 9700, "waiting", pid("p")),
		e(event.EvStop, 9750, "waiting", pid("p")),
	}
	got := Derive(evs, now)
	if len(got) != 3 {
		t.Fatalf("want 3 sessions, got %d", len(got))
	}
	if got[0].SID != "blocked" || got[1].SID != "waiting" || got[2].SID != "running" {
		t.Fatalf("wrong order: %s, %s, %s", got[0].SID, got[1].SID, got[2].SID)
	}
}
