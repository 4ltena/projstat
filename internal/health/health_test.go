package health

import (
	"strings"
	"testing"

	"github.com/4ltena/projstat/internal/classify"
	"github.com/4ltena/projstat/internal/model"
	"github.com/4ltena/projstat/internal/session"
)

const now = int64(1787000000) // fixed clock; every case is relative to this

func day(n int64) int64 { return now - n*86400 }

// daysOf converts a threshold expressed in seconds to whole days, so a test
// case can state its margin relative to the named constant it is probing
// instead of repeating (or silently drifting from) a literal day count.
func daysOf(seconds int64) int64 { return seconds / 86400 }

func TestDerive(t *testing.T) {
	cases := []struct {
		name string
		in   Input
		want Level
		// wantReason is a substring of the primary (first) reason. Empty for
		// levels that never carry reasons (Unknown, Dormant, OnTrack).
		wantReason string
	}{
		{
			name: "no git and no doc is unknown",
			in:   Input{Signals: model.Signals{}},
			want: Unknown,
		},
		{
			name: "parked on main with nothing in flight is dormant",
			in: Input{Signals: model.Signals{
				IsGitRepo: true, Branch: "main", HasUpstream: true,
				// 3x InFlightSeconds: well past the in-flight window.
				LastActivityUnix: day(daysOf(InFlightSeconds) * 3), CommitCount: 9,
			}},
			want: Dormant,
		},
		{
			name: "dirty on main after a year is still dormant",
			in: Input{Signals: model.Signals{
				IsGitRepo: true, Branch: "main", Dirty: true, HasUpstream: true,
				// ~19x InFlightSeconds (roughly a year): dirtiness alone never
				// overrides "parked" once idle clears the in-flight window.
				LastActivityUnix: day(daysOf(InFlightSeconds) * 19), CommitCount: 9,
			}},
			want: Dormant,
		},
		{
			name: "a failed session is off track",
			in: Input{
				Signals:       model.Signals{IsGitRepo: true, Branch: "main", LastActivityUnix: day(1)},
				SessionStatus: session.Failed,
			},
			want:       OffTrack,
			wantReason: "died on an API error",
		},
		{
			name: "review stage stalled for a month is off track",
			in: Input{
				Signals: model.Signals{
					IsGitRepo: true, Branch: "feat/console", OnFeatureBranch: true,
					HasUpstream: true, Ahead: 1,
					// ReviewStalledSeconds + 7 days: past the threshold, not just at it.
					LastActivityUnix: day(daysOf(ReviewStalledSeconds) + 7),
				},
				SubStage: classify.SubReview,
			},
			want:       OffTrack,
			wantReason: "waiting on a merge decision",
		},
		{
			name: "nineteen unpushed commits is off track",
			in: Input{Signals: model.Signals{
				IsGitRepo: true, Branch: "feat/artnet-lighting", OnFeatureBranch: true,
				HasUpstream: true, Ahead: 19, LastActivityUnix: day(5),
			}},
			want:       OffTrack,
			wantReason: "commits not pushed",
		},
		{
			name: "never pushed with real history but recent is at risk",
			in: Input{Signals: model.Signals{
				IsGitRepo: true, Branch: "main", HasUpstream: false,
				CommitCount: 40, LastActivityUnix: day(5),
			}},
			want:       AtRisk,
			wantReason: "has no upstream",
		},
		{
			name: "never pushed with real history and idle a month is off track",
			in: Input{Signals: model.Signals{
				// A feature branch (not main/master), matching the real-world
				// case this rule targets: idle alone would park a project past
				// InFlightSeconds, but OnFeatureBranch keeps it in flight so
				// the never-pushed staleness is reachable and is the finding.
				IsGitRepo: true, Branch: "feat/x", OnFeatureBranch: true, HasUpstream: false,
				CommitCount: 40,
				// NeverPushedStaleSeconds + 15 days: the missing push has become
				// the finding, not just work in progress.
				LastActivityUnix: day(daysOf(NeverPushedStaleSeconds) + 15),
			}},
			want:       OffTrack,
			wantReason: "no upstream and has been idle",
		},
		{
			name: "a blocked session is at risk",
			in: Input{
				Signals:       model.Signals{IsGitRepo: true, Branch: "main", LastActivityUnix: day(1)},
				SessionStatus: session.Blocked,
			},
			want:       AtRisk,
			wantReason: "waiting on a human",
		},
		{
			name: "dirty feature branch untouched for two weeks is at risk",
			in: Input{Signals: model.Signals{
				IsGitRepo: true, Branch: "feat/x", OnFeatureBranch: true, Dirty: true,
				HasUpstream: true,
				// DirtyFeatureStaleSeconds + 6 days: past the threshold.
				LastActivityUnix: day(daysOf(DirtyFeatureStaleSeconds) + 6),
			}},
			want:       AtRisk,
			wantReason: "uncommitted work on",
		},
		{
			name: "a stale current doc is at risk",
			in: Input{Signals: model.Signals{
				IsGitRepo: true, Branch: "feat/y", OnFeatureBranch: true,
				HasUpstream: true, LastActivityUnix: day(2),
				Doc: model.DocInfo{
					Source: "docs/superpowers/CURRENT.md",
					// DocStaleSeconds + 9 days: the doc is stale, not just aging.
					UpdatedUnix: day(daysOf(DocStaleSeconds) + 9),
				},
			}},
			want:       AtRisk,
			wantReason: "days old",
		},
		{
			name: "the hook says the doc was not updated after work",
			in: Input{
				Signals: model.Signals{
					IsGitRepo: true, Branch: "main", LastActivityUnix: day(1),
					Doc: model.DocInfo{Source: "docs/HANDOFF.md", UpdatedUnix: day(1)},
				},
				DocNotUpdated: true,
			},
			want:       AtRisk,
			wantReason: "without updating the current-state document",
		},
		{
			name: "recent work with a fresh doc is on track",
			in: Input{Signals: model.Signals{
				IsGitRepo: true, Branch: "main", HasUpstream: true,
				LastActivityUnix: day(1),
				Doc:              model.DocInfo{Source: "docs/superpowers/CURRENT.md", UpdatedUnix: day(1)},
			}},
			want: OnTrack,
		},
		{
			name: "open tasks keep a project in flight",
			in: Input{Signals: model.Signals{
				IsGitRepo: true, Branch: "main", HasUpstream: true,
				// 3x InFlightSeconds: idle alone would park this, but the open
				// tasks below keep it in flight. The same idle also clears
				// DocStaleSeconds, so the doc-staleness AtRisk rule fires.
				LastActivityUnix: day(daysOf(InFlightSeconds) * 3),
				TasksTotal:       9, TasksComplete: 4,
				Doc: model.DocInfo{Source: "docs/superpowers/CURRENT.md", UpdatedUnix: day(daysOf(InFlightSeconds) * 3)},
			}},
			want:       AtRisk,
			wantReason: "days old",
		},
		{
			name: "an upstream whose remote-tracking ref is gone is at risk",
			in: Input{Signals: model.Signals{
				IsGitRepo: true, Branch: "feat/gone", OnFeatureBranch: true,
				HasUpstream: true, DivergenceUnknown: true, LastActivityUnix: day(1),
			}},
			want:       AtRisk,
			wantReason: "divergence from it is unknown",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Derive(c.in, now)
			if got.Level != c.want {
				t.Errorf("Level = %v, want %v (reasons: %v)", got.Level, c.want, got.Reasons)
			}
			if c.wantReason == "" {
				if len(got.Reasons) != 0 {
					t.Errorf("want no reasons, got %v", got.Reasons)
				}
				return
			}
			if len(got.Reasons) == 0 || !strings.Contains(got.Reasons[0], c.wantReason) {
				t.Errorf("Reasons[0] = %v, want it to contain %q", got.Reasons, c.wantReason)
			}
		})
	}
}

// TestDeriveMultipleConditionsAllContributeReasons covers F2: when several
// conditions hold at once, Derive must not report only the first match. A
// realistic case: no upstream, on a stale dirty feature branch, with a
// current-state document months old — three separate AtRisk-level rules,
// all of which must contribute a reason. It also covers F3's reordering:
// the dirty-feature rule is first in rule order so its reason must lead,
// and the never-pushed rule trails because it is always checked last among
// AtRisk rules (see the comment above Derive).
func TestDeriveMultipleConditionsAllContributeReasons(t *testing.T) {
	idle := daysOf(DirtyFeatureStaleSeconds) + 6 // past dirty-feature, short of never-pushed staleness
	in := Input{Signals: model.Signals{
		IsGitRepo: true, Branch: "feat/x", OnFeatureBranch: true,
		Dirty: true, HasUpstream: false, CommitCount: 40,
		LastActivityUnix: day(idle),
		Doc: model.DocInfo{
			Source:      "docs/superpowers/CURRENT.md",
			UpdatedUnix: day(daysOf(DocStaleSeconds) + 90), // "months old"
		},
	}}
	got := Derive(in, now)
	if got.Level != AtRisk {
		t.Fatalf("Level = %v, want AtRisk (reasons: %v)", got.Level, got.Reasons)
	}
	if len(got.Reasons) != 3 {
		t.Fatalf("want 3 reasons, got %d: %v", len(got.Reasons), got.Reasons)
	}
	if !strings.Contains(got.Reasons[0], "uncommitted work on") {
		t.Errorf("Reasons[0] = %q, want the adopted dirty-feature reason first", got.Reasons[0])
	}
	if !strings.Contains(got.Reasons[1], "days old") {
		t.Errorf("Reasons[1] = %q, want the doc-staleness reason second", got.Reasons[1])
	}
	if !strings.Contains(got.Reasons[2], "has no upstream") {
		t.Errorf("Reasons[2] = %q, want the never-pushed reason last", got.Reasons[2])
	}
}

// TestDeriveBlockedSessionOutranksNeverPushed covers F3: a session waiting on
// a human is actionable this minute; "main has no upstream" is a durability
// fact that holds regardless of the moment. Blocked must be checked — and so
// reported first — before never-pushed.
func TestDeriveBlockedSessionOutranksNeverPushed(t *testing.T) {
	in := Input{
		Signals: model.Signals{
			IsGitRepo: true, Branch: "main", HasUpstream: false,
			CommitCount: 40, LastActivityUnix: day(1),
		},
		SessionStatus: session.Blocked,
	}
	got := Derive(in, now)
	if got.Level != AtRisk {
		t.Fatalf("Level = %v, want AtRisk (reasons: %v)", got.Level, got.Reasons)
	}
	if len(got.Reasons) == 0 || !strings.Contains(got.Reasons[0], "waiting on a human") {
		t.Fatalf("Reasons = %v, want the blocked reason first", got.Reasons)
	}
}

func TestDeriveAlwaysExplainsARiskyLevel(t *testing.T) {
	in := Input{Signals: model.Signals{
		IsGitRepo: true, Branch: "feat/x", OnFeatureBranch: true, Dirty: true,
		HasUpstream: true, LastActivityUnix: day(daysOf(DirtyFeatureStaleSeconds) + 6),
	}}
	got := Derive(in, now)
	if len(got.Reasons) == 0 {
		t.Fatal("AtRisk and OffTrack must always carry at least one reason")
	}
}

func TestDeriveGivesQuietLevelsNoReasons(t *testing.T) {
	in := Input{Signals: model.Signals{
		IsGitRepo: true, Branch: "main", HasUpstream: true, LastActivityUnix: day(1),
	}}
	if got := Derive(in, now); len(got.Reasons) != 0 {
		t.Errorf("OnTrack should not list reasons, got %v", got.Reasons)
	}
}

func TestLevelString(t *testing.T) {
	want := map[Level]string{
		Unknown: "unknown", Dormant: "dormant", OnTrack: "on-track",
		AtRisk: "at-risk", OffTrack: "off-track",
	}
	for l, s := range want {
		if l.String() != s {
			t.Errorf("%d.String() = %q, want %q", l, l.String(), s)
		}
	}
}
