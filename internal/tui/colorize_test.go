package tui

import (
	"testing"

	"github.com/4ltena/projstat/internal/health"
	"github.com/4ltena/projstat/internal/session"
)

// TestSessionMarkColorAgreesWithHealthColorOnSharedSeverities guards the
// bug found live driving the real board: internal/health.Derive escalates
// a session.Blocked session to health.AtRisk only, and a session.Failed one
// to health.OffTrack — sessionMarkColor must color each session status the
// same as healthColor colors the project-level severity health.Derive
// actually assigns it, or the same underlying fact reads as two different
// urgencies depending on which panel shows it (products/ryosei: Sessions
// showed red for a blocked session, Attention/Projects showed yellow for
// the same project's health, before this test existed).
func TestSessionMarkColorAgreesWithHealthColorOnSharedSeverities(t *testing.T) {
	cases := []struct {
		session session.Status
		health  health.Level
	}{
		{session.Blocked, health.AtRisk},
		{session.Failed, health.OffTrack},
	}
	for _, c := range cases {
		got, want := sessionMarkColor(c.session), healthColor(c.health)
		if got != want {
			t.Errorf("sessionMarkColor(%v) = %q, want %q (healthColor(%v), the severity internal/health.Derive actually assigns a project whose only finding is this session status)",
				c.session, got, want, c.health)
		}
	}
}
