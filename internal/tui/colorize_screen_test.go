package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/4ltena/projstat/internal/model"
	"github.com/4ltena/projstat/internal/tui/state"
)

// This file verifies colorizeRows (colorize.go) against a real
// tcell.NewSimulationScreen draw pass, reading actual screen cells the same
// way app_test.go's own tests do (screenLines, borderColorAt) rather than
// trusting the tag string itself: tview's dynamic-color tags and
// tview.Escape's output are only "invisible to on-screen cell width" if the
// library actually behaves the way its own doc comments promise, for this
// package's exact usage (SetDynamicColors(true) on the four side-panel
// views only — see app.go's newDashboard) — this task's own brief singles
// this out as the part to verify, not just claim.

// buildTestDashboard is newTestDashboard's (app_test.go) own recipe,
// generalized to accept a caller-built snapshot instead of always
// attentionSnapshot(): this file needs fixtures with a specific mix of
// health levels attentionSnapshot() cannot produce (it has no OnTrack row —
// see its own doc comment: Attention() itself excludes OnTrack, which is
// exactly why these tests go through the Projects panel instead).
func buildTestDashboard(t *testing.T, snap state.Snapshot, w, h int) (*dashboard, *tview.Application, tcell.SimulationScreen) {
	t.Helper()
	d := newDashboard(snap)
	screen := tcell.NewSimulationScreen("UTF-8")
	app := tview.NewApplication()
	app.SetScreen(screen)
	screen.SetSize(w, h)
	d.wire(app)
	app.ForceDraw()
	return d, app, screen
}

// cellStyleAt returns the foreground/background tcell actually drew at
// (x, y) — the same Style.Decompose() app_test.go's own borderColorAt
// already uses, extended to also report the background, which is what
// tells a selection-highlighted row apart from a merely mark-colored one.
func cellStyleAt(screen tcell.SimulationScreen, x, y int) (fg, bg tcell.Color) {
	cells, w, _ := screen.GetContents()
	fg, bg, _ = cells[y*w+x].Style.Decompose()
	return
}

// threeHealthLevelsSnapshot builds three Projects-panel rows, each driven to
// a distinct health.Level by a rule that does not depend on staleness/idle
// time (internal/health/health.go's own rule table), so LastActivityUnix
// can stay strictly descending in listed order purely to pin down
// state.SortRowsByRecency's tiebreak — Active()'s own sort (pinned,
// priority, then recency; no severity tier) — without a staleness rule
// fighting that ordering:
//
//   - offtrack: HasUpstream && Ahead >= health.AheadOffTrack (10).
//   - ontrack: OnFeatureBranch alone, nothing else — no rule matches, so
//     Derive's own "no reasons collected" default applies.
//   - atrisk: HasUpstream && DivergenceUnknown.
//
// Deliberately not panel_test.go's attentionSnapshot(): Snapshot.Attention()
// excludes OnTrack and Dormant rows by its own doc comment, so it can never
// produce the three-level mix this task's brief asks for; Active() (the
// Projects panel's own row source) has no such exclusion for OnTrack.
func threeHealthLevelsSnapshot() state.Snapshot {
	const now = int64(1787000000)
	projects := []model.Project{
		{
			Path: "tools/offtrack", Name: "offtrack", Stage: model.StageCoding,
			Signals: model.Signals{
				IsGitRepo: true, Branch: "feat/y", HasUpstream: true, Ahead: 15,
				LastActivityUnix: now,
			},
		},
		{
			Path: "tools/ontrack", Name: "ontrack", Stage: model.StageCoding,
			Signals: model.Signals{
				IsGitRepo: true, Branch: "feat/z", OnFeatureBranch: true, CommitCount: 1,
				LastActivityUnix: now - 3600,
			},
		},
		{
			Path: "tools/atrisk", Name: "atrisk", Stage: model.StageCoding,
			Signals: model.Signals{
				IsGitRepo: true, Branch: "feat/x", OnFeatureBranch: true,
				HasUpstream: true, DivergenceUnknown: true,
				LastActivityUnix: now - 7200,
			},
		},
	}
	return state.Build(projects, nil, nil, nil, now)
}

// TestColorizeRowsOnRealScreen covers this task's core risk directly: reads
// real screen cells off a SimulationScreen, not string content, for (a)
// column width staying exactly the panel's inner width on every colorized
// row, (b) the cursor's row carrying the solid blue selection bar, and (c) a
// non-cursor row's mark cell (and only its mark cell) carrying its expected
// health color.
func TestColorizeRowsOnRealScreen(t *testing.T) {
	d, app, screen := buildTestDashboard(t, threeHealthLevelsSnapshot(), 80, 50)

	press(app, d, '2') // focus Projects (panel index 1)
	press(app, d, 'j') // cursor: offtrack(0) -> ontrack(1)

	offsets := panelRowOffsets(49, 4) // 50 rows minus the 1-row status bar
	sideWidth := d.layout.SideWidth(80)
	innerW := sideWidth - 2
	rightBorderCol := sideWidth - 1
	contentTop := offsets[1] + 1 // Projects' own top border is offsets[1]; content starts one row below it

	lines := screenLines(screen)

	// (a) Width safety: the right border sits at the same fixed column on
	// every one of the three rows this snapshot renders. Any drift from the
	// color tags or tview.Escape's own output would show up here first.
	for i := 0; i < 3; i++ {
		row := []rune(lines[contentTop+i])
		if got := row[rightBorderCol]; got != '│' {
			t.Errorf("row %d: right border column %d = %q, want '│' (width drift)", i, rightBorderCol, got)
		}
	}

	// Row 0 (offtrack, not the cursor): mark cell red, a later cell in the
	// same row not.
	if fg, bg := cellStyleAt(screen, 1, contentTop+0); fg != tcell.ColorRed {
		t.Errorf("offtrack row mark fg = %v, want red", fg)
	} else if bg == tcell.ColorBlue {
		t.Error("offtrack row (not the cursor) has a blue background")
	}
	if restFG, _ := cellStyleAt(screen, 6, contentTop+0); restFG == tcell.ColorRed {
		t.Errorf("offtrack row's non-mark cell (column 6) also carries the health color, want only the mark colored")
	}

	// Row 1 (ontrack, and the cursor after one 'j'): every content column
	// carries the selection bar, overriding what would otherwise be its own
	// green mark color — colorizeRows' own documented "overrides any mark
	// color" behavior.
	for x := 1; x <= innerW; x++ {
		fg, bg := cellStyleAt(screen, x, contentTop+1)
		if bg != tcell.ColorBlue {
			t.Errorf("cursor row column %d bg = %v, want blue", x, bg)
		}
		if fg != tcell.ColorWhite {
			t.Errorf("cursor row column %d fg = %v, want white", x, fg)
		}
	}

	// Row 2 (atrisk, not the cursor): mark cell yellow, not blue.
	if fg, bg := cellStyleAt(screen, 1, contentTop+2); fg != tcell.ColorYellow {
		t.Errorf("atrisk row mark fg = %v, want yellow", fg)
	} else if bg == tcell.ColorBlue {
		t.Error("atrisk row (not the cursor) has a blue background")
	}
}

// manyProjectsSnapshot builds n Projects-panel rows, every one OnTrack
// (OnFeatureBranch alone, no rule match) except atRiskIdx, which is driven
// to AtRisk the same idle-independent way threeHealthLevelsSnapshot's own
// atrisk row is (HasUpstream && DivergenceUnknown) so it does not disturb
// the strictly-descending LastActivityUnix ordering every row shares —
// state.SortRowsByRecency then reproduces exactly the listed order, letting
// this test reason about absolute row index directly.
func manyProjectsSnapshot(n, atRiskIdx int) state.Snapshot {
	const now = int64(1787000000)
	projects := make([]model.Project, n)
	for i := 0; i < n; i++ {
		sig := model.Signals{
			IsGitRepo: true, Branch: "feat/z", OnFeatureBranch: true, CommitCount: 1,
			LastActivityUnix: now - int64(i)*3600,
		}
		if i == atRiskIdx {
			sig.HasUpstream = true
			sig.DivergenceUnknown = true
		}
		projects[i] = model.Project{
			Path: fmt.Sprintf("tools/proj%02d", i), Name: fmt.Sprintf("proj%02d", i),
			Stage: model.StageCoding, Signals: sig,
		}
	}
	return state.Build(projects, nil, nil, nil, now)
}

// TestColorizeRowsHighlightTracksTheCursorAcrossAScroll is the brief's own
// named risk: get l.cursor-l.top wrong and the highlight bar lands on the
// wrong visible row the moment a panel scrolls. 15 rows against Projects'
// own inner height (well under 15 at 80x50 — asserted via a scrolled top
// below) forces a scroll; moving the cursor past the viewport and back
// leaves it mid-window, neither the first nor the last visible row, which
// is the case most likely to expose an off-by-window-offset bug that only
// "cursor at row 0" or "cursor at the last row" coverage would miss.
func TestColorizeRowsHighlightTracksTheCursorAcrossAScroll(t *testing.T) {
	const n, atRiskIdx = 15, 9
	d, app, screen := buildTestDashboard(t, manyProjectsSnapshot(n, atRiskIdx), 80, 50)

	press(app, d, '2')
	for i := 0; i < 13; i++ {
		press(app, d, 'j')
	}
	for i := 0; i < 4; i++ {
		press(app, d, 'k')
	}
	if d.projects.cursor != atRiskIdx {
		t.Fatalf("test setup: cursor = %d, want %d", d.projects.cursor, atRiskIdx)
	}
	if d.projects.top == 0 {
		t.Fatal("test setup: panel did not actually scroll (top is still 0)")
	}
	windowedCursor := d.projects.cursor - d.projects.top
	if windowedCursor <= 0 {
		t.Fatalf("test setup: windowedCursor = %d, want > 0 (cursor must not be the first visible row)", windowedCursor)
	}

	offsets := panelRowOffsets(49, 4)
	contentTop := offsets[1] + 1

	// Row 0 of the scrolled viewport must NOT be highlighted: it is merely
	// the first row now visible, not the cursor's row.
	if _, bg := cellStyleAt(screen, 1, contentTop+0); bg == tcell.ColorBlue {
		t.Error("row 0 of the scrolled viewport is highlighted blue, want only the cursor's own row highlighted")
	}

	// The cursor's actual row — windowedCursor rows down from the top of
	// the viewport — must be.
	if _, bg := cellStyleAt(screen, 1, contentTop+windowedCursor); bg != tcell.ColorBlue {
		t.Errorf("cursor row (windowed index %d) bg = %v, want blue", windowedCursor, bg)
	}
}

// TestColorizeRowsEscapesALiteralBracketWithoutCorruptingWidth is item 4
// from this task's own brief: a project whose Path contains a literal "["
// must still display as itself — not swallowed as the start of a color
// tag — with the column count still matching. This is this task's central
// risk landing if it fails: real project paths and next-action text pulled
// from real documents can contain "[", and colorizeRows' own doc comment
// promises tview.Escape neutralizes it without disturbing render's padding
// math.
//
// A decoy row is listed first (more recent LastActivityUnix, so
// SortRowsByRecency keeps it at index 0) specifically so the bracket row
// lands at index 1, not under the default cursor (index 0): otherwise this
// single-panel fixture's own bracket row would always BE the cursor and get
// the solid selection bar instead of its own mark color, which is not what
// this test is checking — TestColorizeRowsOnRealScreen above already covers
// the selection bar itself.
func TestColorizeRowsEscapesALiteralBracketWithoutCorruptingWidth(t *testing.T) {
	const now = int64(1787000000)
	const bracketPath = "x/y[z]"
	projects := []model.Project{
		{
			Path: "tools/decoy", Name: "decoy", Stage: model.StageCoding,
			Signals: model.Signals{
				IsGitRepo: true, OnFeatureBranch: true, CommitCount: 1, LastActivityUnix: now,
			},
		},
		{
			Path: bracketPath, Name: "bracket", Stage: model.StageCoding,
			Signals: model.Signals{
				IsGitRepo: true, OnFeatureBranch: true, CommitCount: 1, LastActivityUnix: now - 3600,
			},
		},
	}
	snap := state.Build(projects, nil, nil, nil, now)

	d, _, screen := buildTestDashboard(t, snap, 80, 50)

	sideWidth := d.layout.SideWidth(80)
	innerW := sideWidth - 2
	rightBorderCol := sideWidth - 1
	offsets := panelRowOffsets(49, 4)
	contentTop := offsets[1] + 1
	bracketRow := contentTop + 1 // index 1: the decoy occupies index 0

	lines := screenLines(screen)
	row := []rune(lines[bracketRow])

	if got := row[rightBorderCol]; got != '│' {
		t.Fatalf("right border column %d = %q, want '│' (width drift from the bracket/escaping)", rightBorderCol, got)
	}

	content := string(row[1:rightBorderCol])
	if got := len([]rune(content)); got != innerW {
		t.Fatalf("content width = %d runes, want exactly %d: %q", got, innerW, content)
	}
	// ProjectList now displays path.Base(r.Path) rather than the full path
	// (see render.ProjectList's own doc comment), so the screen shows just
	// the bracket path's leaf, "y[z]" — still the same literal-bracket
	// content this test exists to check for, just no longer prefixed with
	// the "x/" this fixture's path also happens to carry.
	if wantLeaf := "y[z]"; !strings.Contains(content, wantLeaf) {
		t.Errorf("row content = %q, want it to contain the literal leaf %q with its bracket intact", content, wantLeaf)
	}
	// tview.Escape's own encoding of a literal "[" is "[]" appended right
	// after it; a "[]" surviving unconsumed onto the actual screen would be
	// exactly the "swallowed as markup, or leaked as a stray fragment"
	// failure this test exists to catch.
	if strings.Contains(content, "[]") {
		t.Errorf("row content = %q, an unconsumed [] escape artifact leaked onto the screen", content)
	}

	// The mark still carries its health color (green: OnTrack, the only
	// rule-free row this fixture builds) and no blue selection background —
	// it is not the cursor's row — proving the escaping did not also break
	// colorizeRows' own tag for the mark glyph.
	if fg, bg := cellStyleAt(screen, 1, bracketRow); fg != tcell.ColorGreen {
		t.Errorf("mark fg = %v, want green (OnTrack)", fg)
	} else if bg == tcell.ColorBlue {
		t.Error("bracket row unexpectedly has a blue background (it is not the cursor's row)")
	}
}
