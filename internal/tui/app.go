// Package tui renders the project board in a terminal, in the pane where
// other cmux workspaces keep lazygit.
//
// It owns no processes. Starting an agent or a shell is cmux's job; this
// package only decides what to look at.
package tui

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/4ltena/projstat/internal/board"
	"github.com/4ltena/projstat/internal/config"
	"github.com/4ltena/projstat/internal/eventstore"
	"github.com/4ltena/projstat/internal/paths"
	"github.com/4ltena/projstat/internal/session"
	"github.com/4ltena/projstat/internal/tui/state"
)

// Options is what the subcommand hands the UI.
type Options struct {
	Root   string
	NoCmux bool
}

// Run starts the UI and returns when the user quits.
func Run(opts Options) error {
	snap, err := loadSnapshot(opts.Root, time.Now().Unix())
	if err != nil {
		return err
	}

	d := newDashboard(snap)
	app := tview.NewApplication()
	d.wire(app)
	return app.Run()
}

// loadSnapshot reads the board once: config.Inspect, board.Build, and
// sessions resolved the same way `projstat health` resolves them (see
// health_cmd.go's sessionsByProject, which this mirrors — that function
// lives in package main and cannot be imported from here).
//
// This is a provisional one-shot load. It has no refresh loop and does not
// follow the server's SSE stream; a later task ("data supply and server
// combined use" in the plan) replaces it with a Feed that keeps the
// snapshot current and this function's body should move there rather than
// grow a second implementation beside it.
func loadSnapshot(root string, now int64) (state.Snapshot, error) {
	cfg, _, err := config.Inspect(filepath.Join(root, "projects.toml"), root)
	if err != nil {
		return state.Snapshot{}, fmt.Errorf("config: %w", err)
	}
	projects := board.Build(cfg, root, now)
	sessions := sessionsByProject(root, cfg.Projects, now)
	return state.Build(projects, sessions, nil, nil, now), nil
}

// sessionsByProject reads the event log, derives every live session, and
// groups them by the project each resolves to via config.ResolveProject.
// Every failure here — no state home yet, no event log yet — yields an
// empty result rather than an error, so the board still starts.
func sessionsByProject(root string, projects []config.Project, now int64) map[string][]session.Session {
	byPath := map[string][]session.Session{}

	home, err := paths.StateHome()
	if err != nil {
		return byPath
	}
	evs, _, err := eventstore.ReadAll(paths.EventsDir(home))
	if err != nil {
		return byPath
	}
	for _, s := range session.Derive(evs, now) {
		pc, ok := config.ResolveProject(s.CWD, root, projects)
		if !ok {
			continue
		}
		byPath[pc.Path] = append(byPath[pc.Path], s)
	}
	return byPath
}

// dashboard is the whole board: the four side panels, the reflecting main
// panel, the layout that tracks focus, and the tview primitives they draw
// into.
type dashboard struct {
	app  *tview.Application
	snap state.Snapshot
	mode ScreenMode

	attention *Attention
	projects  *Projects
	sessions  *Sessions
	tasks     *Tasks
	main      *Main
	layout    *Layout

	views      map[string]*tview.TextView
	mainView   *tview.TextView
	statusView *tview.TextView

	root       *tview.Flex
	panelsFlex *tview.Flex
	sideFlex   *tview.Flex
}

func newDashboard(snap state.Snapshot) *dashboard {
	d := &dashboard{snap: snap, mode: ScreenNormal}

	d.attention = NewAttention()
	d.projects = NewProjects()
	d.sessions = NewSessions()
	d.tasks = NewTasks()
	d.main = NewMain()

	sides := []Context{d.attention, d.projects, d.sessions, d.tasks}
	d.layout = NewLayout(sides, d.main)

	d.views = make(map[string]*tview.TextView, len(sides))
	for _, ctx := range sides {
		d.views[ctx.Key()] = newPanelView()
	}
	d.mainView = newPanelView()

	d.statusView = tview.NewTextView()
	d.statusView.SetDynamicColors(false)
	d.statusView.SetWrap(false)

	d.sideFlex = tview.NewFlex().SetDirection(tview.FlexRow)
	d.panelsFlex = tview.NewFlex().SetDirection(tview.FlexColumn)
	d.root = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(d.panelsFlex, 0, 1, true).
		AddItem(d.statusView, 1, 0, false)

	return d
}

// newPanelView is a bordered, unwrapped, no-dynamic-colors TextView — the
// shape every panel frame shares. tview's dynamic-color markup is
// deliberately never enabled: it would let escape-like "[x]" sequences in a
// project's own text change the display, and it would desync render.Width's
// column accounting from what the terminal actually draws.
func newPanelView() *tview.TextView {
	v := tview.NewTextView()
	v.SetDynamicColors(false)
	v.SetWrap(false)
	v.SetBorder(true)
	return v
}

// wire attaches the dashboard to a live Application: input handling, the
// draw-time layout/render pass, and the root primitive.
func (d *dashboard) wire(app *tview.Application) {
	d.app = app
	app.SetInputCapture(d.handleKey)
	app.SetBeforeDrawFunc(d.redraw)
	app.SetRoot(d.root, true)
}

// handleKey is the whole key-routing policy, in one place, in priority
// order:
//
//  1. A key the focused context declares in its own Bindings() claims it
//     first. Nothing declares q or Ctrl+C locally today, so this changes
//     nothing observable yet — but it is what lets a future text-owning
//     context (Task 15's filter) shadow even a normally-global key, by
//     simply having focus and being asked first, exactly as Context's own
//     doc comment describes.
//  2. Panel-cycling and screen-mode keys (chrome, not any one panel's own).
//  3. GlobalKeys (q, Ctrl+C) — quits from anywhere.
//
// Returning nil consumes the event; tview redraws automatically afterward
// (see Application.Run — a nil result from SetInputCapture's function
// triggers a draw before the next event is read). Returning ev unchanged
// leaves it for tview's own default handling.
func (d *dashboard) handleKey(ev *tcell.EventKey) *tcell.EventKey {
	name := KeyName(ev)

	focused := d.layout.Focused()
	for _, b := range focused.Bindings() {
		if !MatchKey(b, name) {
			continue
		}
		if b.Handler != nil {
			_ = b.Handler()
		} else {
			d.moveFocused(name)
		}
		return nil
	}

	switch name {
	case "1", "2", "3", "4":
		d.layout.FocusIndex(int(name[0] - '0'))
		return nil
	case "Tab":
		d.layout.Next()
		return nil
	case "Backtab":
		d.layout.Prev()
		return nil
	case "+":
		d.mode = d.mode.Next()
		return nil
	case "_":
		d.mode = d.mode.Prev()
		return nil
	}

	for _, b := range GlobalKeys {
		if MatchKey(b, name) {
			if d.app != nil {
				d.app.Stop()
			}
			return nil
		}
	}

	return ev
}

// moveFocused runs the movement convention every list panel shares (j/k,
// Down/Up) via a structural check rather than a per-panel Handler: none of
// the four panels' Bindings() set Handler for these, by design (see
// panel_attention.go), so this is the fallback that actually does it.
func (d *dashboard) moveFocused(name string) {
	type mover interface {
		MoveDown()
		MoveUp()
	}
	m, ok := d.layout.Focused().(mover)
	if !ok {
		return
	}
	switch name {
	case "j", "Down":
		m.MoveDown()
	case "k", "Up":
		m.MoveUp()
	}
}

// redraw is the one place a frame gets built: it runs as tview's
// before-draw hook, after the root primitive already has this cycle's real
// screen rect (see Application.draw) and before anything is actually drawn
// — the correct, and only reliably testable, place to size and fill every
// panel for both a live terminal and a tcell.SimulationScreen in a test.
func (d *dashboard) redraw(tcell.Screen) bool {
	_, _, totalW, totalH := d.root.GetRect()
	if totalW <= 0 || totalH <= 0 {
		return false
	}
	panelsHeight := totalH - 1 // the status bar's own fixed row
	if panelsHeight < 0 {
		panelsHeight = 0
	}

	visible := VisibleSides(d.mode, d.layout.Sides(), d.layout.FocusedIndex())
	showMain := ShowMain(d.mode)

	sideWidth := 0
	switch {
	case len(visible) == 0:
		sideWidth = 0
	case !showMain:
		// The one visible side panel is also the only thing on screen.
		sideWidth = totalW
	default:
		sideWidth = d.layout.SideWidth(totalW)
	}

	d.panelsFlex.Clear()
	d.sideFlex.Clear()

	if len(visible) > 0 {
		heights := splitEvenly(panelsHeight, len(visible))
		// Attention and Projects render first (whichever of them is
		// visible): Tasks' content depends on syncTasksProject below having
		// already read a fresh Selected() off of whichever one has focus,
		// and the focused panel is always the visible one in Half/Full mode.
		for i, ctx := range visible {
			if ctx.Key() == d.tasks.Key() {
				continue
			}
			d.addSidePanel(ctx, sideWidth, heights[i])
		}
		d.syncTasksProject()
		for i, ctx := range visible {
			if ctx.Key() != d.tasks.Key() {
				continue
			}
			d.addSidePanel(ctx, sideWidth, heights[i])
		}
		d.panelsFlex.AddItem(d.sideFlex, sideWidth, 0, false)
	} else {
		d.syncTasksProject()
	}

	if showMain {
		mainWidth := totalW - sideWidth
		if len(visible) == 0 {
			mainWidth = totalW
		}
		d.resolveMain()
		d.setPanelContent(d.mainView, d.main, mainWidth, panelsHeight)
		d.panelsFlex.AddItem(d.mainView, 0, 1, false)
	}

	d.paintBorders()
	d.statusView.SetText(StatusBar(focusedBindings(d.layout.Focused()), GlobalKeys, totalW))

	return false
}

func (d *dashboard) addSidePanel(ctx Context, width, height int) {
	v := d.views[ctx.Key()]
	d.setPanelContent(v, ctx, width, height)
	d.sideFlex.AddItem(v, height, 0, false)
}

// setPanelContent renders ctx into v at v's own upcoming outer size, minus
// the one cell of border on every side SetBorder(true) always reserves.
func (d *dashboard) setPanelContent(v *tview.TextView, ctx Context, outerW, outerH int) {
	v.SetTitle(ctx.Title())
	innerW, innerH := outerW-2, outerH-2
	if innerW < 0 {
		innerW = 0
	}
	if innerH < 0 {
		innerH = 0
	}
	lines := ctx.Render(d.snap, innerW, innerH)
	v.SetText(strings.Join(lines, "\n"))
}

// syncTasksProject is the mechanism the Tasks panel uses to learn which
// project it shows: whenever the Attention or Projects panel has focus, its
// current Selected() becomes Tasks' project. Focus is exclusive — only one
// panel has it — so this never has to arbitrate between the two; whichever
// of them isn't focused simply doesn't run this frame, and Tasks keeps
// showing whatever it was last pointed at.
//
// This lives in dashboard rather than Layout because Layout only knows
// Context, which has no SetProject — Tasks' own concern, not the generic
// layout's.
func (d *dashboard) syncTasksProject() {
	focused := d.layout.Focused()
	var path string
	switch focused.Key() {
	case d.attention.Key():
		path = d.attention.Selected()
	case d.projects.Key():
		path = d.projects.Selected()
	default:
		return
	}
	if row, ok := rowByPath(d.snap.Rows, path); ok {
		d.tasks.SetProject(row)
	}
}

// resolveMain is the other half of "the main panel is a pure reflection":
// every frame, after the focused side panel has rendered (and so has a
// current Selected()), Main is pointed at whatever row that resolves to.
func (d *dashboard) resolveMain() {
	selected := d.layout.Focused().Selected()
	if selected == "" {
		d.main.Clear()
		return
	}
	if row, ok := rowByPath(d.snap.Rows, selected); ok {
		d.main.SetRow(row)
		return
	}
	// Sessions.Selected() returns a CWD, not a path (see panel_sessions.go):
	// try matching it against whichever row state.Build already resolved a
	// session onto. A session that isn't any row's "most urgent" pick (the
	// second of two sessions sharing a project) resolves to no row, and Main
	// shows the same "nothing selected" state as an empty panel — there is
	// no per-session detail view to fall back to.
	if row, ok := rowBySessionCWD(d.snap.Rows, selected); ok {
		d.main.SetRow(row)
		return
	}
	d.main.Clear()
}

func rowByPath(rows []state.Row, path string) (state.Row, bool) {
	for _, r := range rows {
		if r.Path == path {
			return r, true
		}
	}
	return state.Row{}, false
}

func rowBySessionCWD(rows []state.Row, cwd string) (state.Row, bool) {
	for _, r := range rows {
		if r.Session != nil && r.Session.CWD == cwd {
			return r, true
		}
	}
	return state.Row{}, false
}

// paintBorders is the only visible sign of which panel has focus: its frame
// turns green, every other frame holds tview's own default border color.
func (d *dashboard) paintBorders() {
	focused := d.layout.Focused()
	for _, ctx := range d.layout.Sides() {
		colorFrame(d.views[ctx.Key()], ctx.Key() == focused.Key())
	}
	colorFrame(d.mainView, focused.Key() == d.main.Key())
}

func colorFrame(v *tview.TextView, isFocused bool) {
	if isFocused {
		v.SetBorderColor(tcell.ColorGreen)
		return
	}
	v.SetBorderColor(tview.Styles.BorderColor)
}

// focusedBindings is GlobalKeys' local counterpart for the status bar: the
// focused context's own declared bindings.
func focusedBindings(ctx Context) BindingSet { return ctx.Bindings() }

// splitEvenly divides total into n non-negative parts that sum back to
// total exactly, front-loading the remainder — the same "earlier items
// absorb the odd cell" rule tview's own Flex uses for proportional items,
// applied here to fixed sizes this package computes itself rather than
// leaving to Flex, so the exact row count handed to each panel's Render is
// known before that panel is asked to fill it.
func splitEvenly(total, n int) []int {
	if n <= 0 {
		return nil
	}
	out := make([]int, n)
	base, rem := total/n, total%n
	for i := range out {
		out[i] = base
		if i < rem {
			out[i]++
		}
	}
	return out
}
