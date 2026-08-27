// Package tui renders the project board in a terminal, in the pane where
// other cmux workspaces keep lazygit.
//
// It owns no processes. Starting an agent or a shell is cmux's job; this
// package only decides what to look at.
package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"github.com/4ltena/projstat/internal/annot"
	"github.com/4ltena/projstat/internal/cmuxlink"
	"github.com/4ltena/projstat/internal/config"
	"github.com/4ltena/projstat/internal/model"
	"github.com/4ltena/projstat/internal/paths"
	"github.com/4ltena/projstat/internal/tui/render"
	"github.com/4ltena/projstat/internal/tui/state"
)

// Options is what the subcommand hands the UI.
type Options struct {
	Root   string
	NoCmux bool
}

// undoStackLimit bounds how many annotation edits z/Z can step back and
// forward through in one session — generous enough that a real editing
// burst never runs out, small enough that it stays a fixed cost rather than
// growing for the life of the process (see undo.go's own doc comment: it
// covers annotation edits, and only those).
const undoStackLimit = 100

// initialSnapshotTimeout bounds how long Run will wait for a feed's very
// first snapshot before giving up. Both Feed implementations publish one
// synchronously before their constructor returns (NewLocalFeed primes its
// cache; NewSSEFeed waits out its own, shorter sseFirstEventTimeout) — this
// is a last-resort backstop, not the normal path.
const initialSnapshotTimeout = 5 * time.Second

// Run starts the UI and returns when the user quits.
func Run(opts Options) error {
	home, err := paths.StateHome()
	if err != nil {
		return fmt.Errorf("state home: %w", err)
	}
	// Open treats every failure to read as an empty store rather than an
	// error (see annot.Open's own doc comment) — the annotations are a
	// convenience, and the projects are the point — so this branch is
	// defensive rather than reachable today.
	store, err := annot.Open(home)
	if err != nil {
		return fmt.Errorf("annotations: %w", err)
	}

	cfg, _, err := config.Inspect(filepath.Join(opts.Root, "projects.toml"), opts.Root)
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}

	// ChooseFeed subscribes to a running server if one answers, or scans
	// locally itself if none does — see feed.go's own doc comment on why
	// both exist and neither is required.
	feed, err := ChooseFeed(opts.Root, cfg, store)
	if err != nil {
		return fmt.Errorf("feed: %w", err)
	}
	defer feed.Close()

	var snap state.Snapshot
	select {
	case snap = <-feed.Snapshots():
	case <-time.After(initialSnapshotTimeout):
		return fmt.Errorf("feed: no initial snapshot within %s", initialSnapshotTimeout)
	}

	d := newDashboard(snap)
	d.annots = store
	d.undo = NewUndoStack(undoStackLimit)
	d.projectsRoot = opts.Root
	d.noCmux = opts.NoCmux
	d.feed = feed

	app := tview.NewApplication()
	d.wire(app)

	// pumpFeed runs off the UI goroutine — the board's first background
	// writer (see this task's own report) — and only ever touches d via
	// app.QueueUpdateDraw, never directly; see pumpFeed's own doc comment
	// for why stop exists and is closed only after app.Run() has already
	// returned.
	stop := make(chan struct{})
	go d.pumpFeed(app, feed, stop)

	err = app.Run()
	close(stop)
	return err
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

	// noCmux is opts.NoCmux, threaded through the same way d.projectsRoot
	// is (see Run's own wiring) — chromeKeys() checks it alongside
	// cmuxlink.Available() so -no-cmux actually suppresses o/O/r instead of
	// merely being parsed, documented, and stored without effect. Left
	// false by every test that builds a dashboard via newDashboard
	// directly, without going through Run — the same "only Run wires it"
	// convention d.projectsRoot's own doc comment already establishes.
	noCmux bool

	// annots is the on-disk annotation store: priority, pin, snooze, note —
	// the operator's own judgement layered over what the scan derived (see
	// internal/annot's own doc comment). Only Run wires a real one; every
	// Handler that touches it (bumpPriority, togglePin, startMemo,
	// startSnooze, applyUndo, applyRedo) guards with a nil check first
	// rather than assuming it is always set, which is what keeps every
	// test that builds a dashboard via newDashboard directly (not through
	// Run) safe without also wiring a store.
	annots *annot.Store
	// undo covers annotation edits and nothing else — see undo.go's own
	// doc comment. Same nil-guard rule as annots.
	undo *UndoStack

	views      map[string]*tview.TextView
	mainView   *tview.TextView
	statusView *tview.TextView

	root       *tview.Flex
	panelsFlex *tview.Flex
	sideFlex   *tview.Flex

	// prompt is the modal "/" or Ctrl+S text-entry Context, non-nil only
	// while the user is actively typing into it — see startSearch,
	// startFilter, and prompt.go's own doc comment.
	prompt *prompt

	// pages holds the board (always visible), the ? screen (shown only
	// while helpOpen), and the command palette (shown only while palette
	// is non-nil) as overlapping layers — see openHelp/closeHelp,
	// openPalette/closePalette, and redraw's own doc comment on why
	// totalW/totalH are read off pages rather than off root.
	pages    *tview.Pages
	helpView *tview.TextView
	help     *helpScreen
	helpOpen bool
	// helpScroll is the help screen's own scroll offset in lines, clamped in
	// refreshHelp once the real line count for the current frame is known —
	// the same "adjust freely, clamp at render time" idiom list.clamp
	// (panel_list.go) already uses for the four side panels' cursors.
	helpScroll int

	// palette is ":" — see palette.go's own doc comment. Non-nil only while
	// the overlay is open, the same nil-as-closed convention d.prompt
	// already uses, and checked the same way in footerText/redraw.
	palette *palette
	// paletteView is the bordered box the overlay's own query line and
	// filtered list are drawn into every frame (refreshPalette); paletteRow
	// and paletteCol are the two nested Flexes that center it — a fixed-size
	// item between two proportional spacers on each axis, tview's own
	// standard "centered modal" shape — rather than covering the whole
	// screen the way d.helpView does, so the board stays visible around it.
	paletteView *tview.TextView
	paletteRow  *tview.Flex
	paletteCol  *tview.Flex
	// feed supplies live snapshots and is nil until Run assigns it (the same
	// nil-guard convention d.annots and d.undo already use for every
	// dashboard built directly via newDashboard, as every test in this
	// package does unless it sets d.feed itself) — see feed.go's own doc
	// comment on Feed, reloadBoard, and pumpFeed/applyFeedSnapshot below.
	feed Feed

	// log is the small panel under the main one, toggled with @ — see
	// logpanel.go's own doc comment on why it exists instead of streaming
	// subprocesses the way lazygit does.
	log        *Log
	logView    *tview.TextView
	logVisible bool

	// confirm is "are you sure" — see modal.go's own doc comment and
	// Confirm below. Non-nil only while the overlay is open, the same
	// nil-as-closed convention d.prompt and d.palette already use.
	confirm     *confirmModal
	confirmView *tview.TextView
	confirmRow  *tview.Flex
	confirmCol  *tview.Flex

	// runCmux executes one built cmux argv. Defaults to cmuxlink.Run in
	// newDashboard; every test that needs to observe what o/O/r built,
	// without ever starting a real cmux process, replaces this instead —
	// the same seam d.feed already is for live snapshots (see this
	// struct's own doc comment on that field).
	runCmux func([]string) error

	// flash is the footer's own transient status line — the one place a
	// cmux error surfaces (see openInCmux/newCmuxWorkspace/resumeInCmux):
	// never a modal, per this task's own brief, since a failed cmux call is
	// not important enough to block on, only to know about. Cleared by the
	// next cmux success, same as before, but now also by handleKey's own
	// very first line on every subsequent keypress — a stale error no
	// longer survives past the next real interaction just because cmux
	// never got called again, which is what let it silently defeat Tasks
	// 13/16's own two-tier drop guarantee for ? (footerLine's priority
	// order: prompt -> search status -> flash -> StatusBar) for the rest
	// of a session after a single failure.
	flash string

	// projectsRoot is opts.Root, threaded through the same way d.feed is
	// (see Run's own wiring) — state.Row.Path is relative to it, not to
	// this process's own working directory (see internal/board/build.go:
	// model.Project.Path is pc.Path straight from projects.toml, joined
	// with root only where board.Build itself needs an absolute path).
	// resolveProjectPath below needs this to build a real filesystem path
	// for cmux; every test that builds a dashboard via newDashboard
	// directly, without going through Run, leaves this "" and is expected
	// to hand resolveProjectPath an already-absolute row.Path instead — the
	// same nil-guard convention d.annots/d.undo/d.feed already establish
	// for exactly this "only Run wires it" reason.
	projectsRoot string
}

// pageBoard and pageHelp name the two layers of d.pages.
//
// logPanelHeight is the log panel's total outer height (border included),
// per the task brief: "@ はメインパネルの下に高さ6のTextViewを出し入れする" — a fixed
// 6 rows, not proportional, so toggling it never reflows the side panels'
// own row math beyond a constant subtraction.
//
// logCapacity bounds the log's memory rather than its display: a board left
// running for a week must not grow this forever (see logpanel.go's own doc
// comment), while still keeping enough history that scrolling back is
// meaningful. It is deliberately larger than any terminal's visible rows —
// display-time truncation to what fits is refreshLog's job, not Log's own
// (see Log.Lines's doc comment: "renders oldest first", the whole buffer).
const (
	pageBoard      = "board"
	pageHelp       = "help"
	pagePalette    = "palette"
	pageConfirm    = "confirm"
	logPanelHeight = 6
	logCapacity    = 500

	// confirmWidth is the confirm overlay's own fixed column budget, the
	// same clamped-down-on-a-narrow-terminal treatment paletteWidth gets
	// below. Narrower than paletteWidth: this box holds a title and one
	// question line, never a scrolling list.
	confirmWidth = 48

	// paletteWidth is the overlay's own fixed column budget, clamped down by
	// refreshPalette on a narrower terminal — wide enough to show a label
	// and its keys on one line without wrapping (this package renders no
	// wrapped TextView anywhere), narrow enough that the board is still
	// visible around it, which is the one thing that makes this a centered
	// overlay rather than help's own full-screen replace.
	paletteWidth = 56
	// paletteMaxRows bounds how many filtered entries are drawn at once,
	// clamped down further by the terminal's own height the same way
	// paletteWidth is — list's own clamp (panel_list.go) scrolls the
	// cursor through whatever does not fit, the same windowing every side
	// panel already relies on.
	paletteMaxRows = 12
)

func newDashboard(snap state.Snapshot) *dashboard {
	d := &dashboard{snap: snap, mode: ScreenNormal}

	d.attention = NewAttention()
	// onSnooze needs the annotation store, the undo stack, and the command
	// log, none of which Attention itself has — see panel_attention.go's
	// own doc comment on the field, and startSnooze below.
	d.attention.onSnooze = d.startSnooze
	d.projects = NewProjects()
	d.sessions = NewSessions()
	d.tasks = NewTasks()
	d.main = NewMain()

	sides := []Context{d.attention, d.projects, d.sessions, d.tasks}
	d.layout = NewLayout(sides, d.main)

	d.views = make(map[string]*tview.TextView, len(sides))
	for _, ctx := range sides {
		v := newPanelView()
		v.SetDynamicColors(true)
		d.views[ctx.Key()] = v
	}
	d.mainView = newPanelView()

	d.statusView = tview.NewTextView()
	d.statusView.SetDynamicColors(false)
	d.statusView.SetWrap(false)

	d.log = NewLog(logCapacity)
	// The very first "a snapshot was built" line: every subsequent one comes
	// from applyFeedSnapshot, once d.feed's own tick starts producing (see
	// its own doc comment) — newDashboard itself has no feed yet (only Run
	// wires one; see d.feed's own doc comment), so this one line is the only
	// scan event a dashboard built directly via newDashboard, as every test
	// in this package does, will ever see.
	d.log.Add("scan", fmt.Sprintf("loaded %d project(s), %d session(s)", len(snap.Rows), len(snap.Sessions)))
	d.logView = newPanelView()

	d.helpView = newPanelView()
	d.help = newHelpScreen(d.closeHelp, d.scrollHelp)

	// The palette overlay: a bordered box (paletteView) fixed-sized and
	// centered by two nested Flexes, each a proportional spacer on either
	// side of the one fixed-size real item — tview's own standard recipe
	// for a centered modal, confirmed against its own Flex.Draw (a nil
	// item consumes space but draws nothing) rather than assumed. The exact
	// fixed sizes are placeholders here; refreshPalette sets the real ones
	// every frame once it knows how many entries are actually showing and
	// how much room the current terminal has (redraw's own ResizeItem
	// idiom, already used for d.logView below).
	d.paletteView = newPanelView()
	d.paletteRow = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(nil, 0, 1, false).
		AddItem(d.paletteView, 0, 1, true).
		AddItem(nil, 0, 1, false)
	d.paletteCol = tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(nil, 0, 1, false).
		AddItem(d.paletteRow, 0, 1, true).
		AddItem(nil, 0, 1, false)

	// The confirm overlay: the same centered-Flex-over-a-bordered-TextView
	// recipe d.paletteView/paletteRow/paletteCol above already uses, sized
	// for one title and one question line instead of a filtered list — see
	// refreshConfirm's own doc comment for the exact sizes.
	d.confirmView = newPanelView()
	d.confirmRow = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(nil, 0, 1, false).
		AddItem(d.confirmView, 0, 1, true).
		AddItem(nil, 0, 1, false)
	d.confirmCol = tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(nil, 0, 1, false).
		AddItem(d.confirmRow, 0, 1, true).
		AddItem(nil, 0, 1, false)

	// cmuxlink.Run is the real default; every wiring test that needs to
	// observe what o/O/r actually built replaces this field instead — see
	// its own doc comment above, and cmuxlink's own: "tests must never
	// execute cmux."
	d.runCmux = cmuxlink.Run

	d.sideFlex = tview.NewFlex().SetDirection(tview.FlexRow)
	d.panelsFlex = tview.NewFlex().SetDirection(tview.FlexColumn)
	d.root = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(d.panelsFlex, 0, 1, true).
		// Fixed size starts at 0 (hidden); redraw's own ResizeItem call
		// grows it to logPanelHeight while logVisible, and back to 0 when
		// not — see redraw's doc comment on why this uses ResizeItem rather
		// than Clear()+rebuild the way panelsFlex/sideFlex do every frame.
		AddItem(d.logView, 0, 0, false).
		AddItem(d.statusView, 1, 0, false)

	d.pages = tview.NewPages().
		AddPage(pageBoard, d.root, true, true).
		AddPage(pageHelp, d.helpView, true, false).
		AddPage(pagePalette, d.paletteCol, true, false).
		AddPage(pageConfirm, d.confirmCol, true, false)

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
	app.SetMouseCapture(d.handleMouse)
	app.EnableMouse(true)
	app.SetBeforeDrawFunc(d.redraw)
	app.SetRoot(d.pages, true)
}

// handleKey is the whole key-routing policy, in one place, in priority
// order:
//
//  1. A key the focused context declares in its own Bindings() claims it
//     first. This is what lets a text-owning context — the "/" and Ctrl+S
//     prompt this task adds — shadow even a normally-global key, by simply
//     having modal focus and being asked first, exactly as Context's own
//     doc comment describes: typing q into the prompt inserts a "q" rather
//     than falling through to GlobalKeys' quit.
//  2. chromeKeys() — panel-cycling, screen-mode, and prompt-opening keys
//     (chrome, not any one panel's own).
//  3. GlobalKeys (q, Ctrl+C) — quits from anywhere.
//
// Between steps 1 and 2, a text-owning focused context (the search/filter
// prompt) also gets first refusal on any plain typed character that did not
// match one of its own named Bindings() — see the textInput catch-all
// below.
//
// Returning nil consumes the event; tview redraws automatically afterward
// (see Application.Run — a nil result from SetInputCapture's function
// triggers a draw before the next event is read). Returning ev unchanged
// leaves it for tview's own default handling.
func (d *dashboard) handleKey(ev *tcell.EventKey) *tcell.EventKey {
	// Clears any *stale* flash left over from a previous keypress before
	// this keypress's own handling runs — see d.flash's own doc comment.
	// If this keypress's own Handler triggers a new cmux failure via
	// runCmuxLogged, that call happens later in this same invocation and
	// sets d.flash again afterward, so a fresh failure still displays for
	// this frame and clears itself on the *next* keypress — "cleared on
	// next interaction," not "cleared only by the next cmux success."
	d.flash = ""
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

	// A text-owning context (the search/filter prompt) claims every
	// remaining printable keystroke directly off the event's own rune,
	// rather than through a declared Binding: no static Keys list could
	// ever enumerate every Unicode code point a real project path or
	// category might contain — this board renders Japanese from real
	// project documents — so a prompt does not try to declare one. This is
	// also what makes q insert a "q" instead of quitting: q never has to be
	// a special case here, because every plain rune, q included, takes this
	// same path before GlobalKeys is ever consulted.
	if ti, ok := focused.(textInput); ok && ev.Key() == tcell.KeyRune {
		ti.InsertRune(ev.Rune())
		return nil
	}

	for _, b := range d.chromeKeys() {
		if MatchKey(b, name) {
			if b.Handler != nil {
				_ = b.Handler()
			}
			return nil
		}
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

// handleMouse is this package's own mouse routing, the mouse counterpart to
// handleKey — see this task's own brief on why it swallows every event it
// acts on (returns nil) rather than letting tview's own primitives see it:
// TextView.MouseHandler's own default behavior on MouseLeftDown calls
// tview's native setFocus, which would create a second, parallel focus
// system alongside Layout's own — exactly what this package has always
// avoided (see modal.go's doc comment on confirmModal).
//
// Three things are handled: a click on any side panel focuses it through
// Layout.Focus, a click on the main panel focuses it through
// Layout.FocusMain (never tview's native focus either way), and a hover
// (MouseMove, no button) over the row currently under the pointer moves
// that panel's own cursor to it — but only while that panel already has
// focus (Layout.Underlying()), the same "which panel is focused" gate
// handleKey's own routing already uses for j/k. Hovering an unfocused
// panel does nothing; use a click to focus it first.
//
// Both cases are also gated on d.layout.Modal() == nil, the same "modal
// takes focus ahead of sides/main entirely" invariant openPalette and
// friends already enforce for keyboard input. pageBoard stays visible
// (just visually covered) while a modal is drawn on top of it, so the four
// side TextViews keep real, current, hittable rects the whole time a
// modal has focus — without this guard, a click could silently reassign
// Layout.focused out from under the modal (surfacing only once the modal
// closes and ClearModal restores "whatever had focus before" — now the
// wrong panel), and a stray hover could move an invisible panel's cursor
// unnoticed. None of this package's modals (help/palette/confirm/prompt)
// have any mouse handling of their own — they are deliberately
// keyboard-only Contexts, not raw tview primitives — so a modal-open mouse
// event is swallowed outright (returns nil) rather than left for the
// invisible board underneath to react to.
//
// Every other action (right-click, scroll wheel, drag, etc.) passes
// through unchanged to whatever tview would otherwise do with it — this
// package claims only the mouse actions it actually has a use for.
func (d *dashboard) handleMouse(event *tcell.EventMouse, action tview.MouseAction) (*tcell.EventMouse, tview.MouseAction) {
	x, y := event.Position()
	switch action {
	case tview.MouseLeftDown, tview.MouseLeftClick:
		if d.layout.Modal() != nil {
			return nil, action
		}
		if ctx, ok := d.sideAt(x, y); ok {
			d.layout.Focus(ctx.Key())
			return nil, action
		}
		if d.mainView.InRect(x, y) {
			d.layout.FocusMain()
			return nil, action
		}
	case tview.MouseMove:
		if d.layout.Modal() != nil {
			return nil, action
		}
		focused := d.layout.Underlying()
		hv, ok := focused.(hoverable)
		if !ok {
			break
		}
		v, ok := d.views[focused.Key()]
		if !ok || !v.InRect(x, y) {
			break
		}
		_, innerY, _, _ := v.GetInnerRect()
		if idx, ok := hv.RowAtOffset(y - innerY); ok {
			hv.SetCursor(idx)
			return nil, action
		}
	}
	return event, action
}

// sideAt is handleMouse's own hit test: which side panel's screen box (if
// any) contains (x, y). Uses InRect (the whole box, border included) rather
// than InInnerRect — a click that lands on a panel's own border still
// reasonably focuses it, and for the hover case in handleMouse,
// RowAtOffset's own bounds check already rejects a border-row offset, so
// there is nothing extra InInnerRect buys here for the cost of a second,
// slightly different hit-test.
func (d *dashboard) sideAt(x, y int) (Context, bool) {
	for _, ctx := range d.layout.Sides() {
		if v, ok := d.views[ctx.Key()]; ok && v.InRect(x, y) {
			return ctx, true
		}
	}
	return nil, false
}

// textInput is implemented by any focused Context that wants to swallow
// arbitrary typed runes rather than have them matched against a declared
// Binding — see handleKey's catch-all above. Only *prompt implements it
// today.
type textInput interface {
	InsertRune(r rune)
}

// chromeKeys are the panel-cycling, screen-mode, and prompt-opening keys —
// chrome, not any one panel's own Bindings(). A *dashboard method rather
// than a package-level var like GlobalKeys because each Handler closes over
// d itself (FocusIndex needs d.layout, "/" needs d.startSearch, ...).
//
// This is also the single source of truth handleKey's own switch used to
// duplicate by hand — declaring "1".."4"/Tab/Backtab/+/_ as literal case
// labels here and, separately, as literal strings in handleKey. That was
// exactly the shape of bug this task's ADD-ON closes for every panel's own
// Bindings(): a key that only exists as a hand-typed string in one place is
// one edit away from silently drifting out of sync with reality. Declaring
// it here once means TestEveryDeclaredKeyIsReachable enumerates it the same
// way it enumerates GlobalKeys and every panel's Bindings(), and a later
// help screen can too.
func (d *dashboard) chromeKeys() BindingSet {
	bs := make(BindingSet, 0, len(d.layout.Sides())+7)
	for i := range d.layout.Sides() {
		n := i + 1
		bs = append(bs, Binding{
			Keys: []string{strconv.Itoa(n)}, Description: fmt.Sprintf("focus panel %d", n),
			Handler: func() error { d.layout.FocusIndex(n); return nil },
		})
	}
	bs = append(bs, Binding{
		Keys: []string{"0"}, Description: "focus detail",
		Handler: func() error { d.layout.FocusMain(); return nil },
	})
	bs = append(bs,
		Binding{Keys: []string{"Tab"}, Description: "next panel", Handler: func() error { d.layout.Next(); return nil }},
		Binding{Keys: []string{"Backtab"}, Description: "prev panel", Handler: func() error { d.layout.Prev(); return nil }},
		Binding{Keys: []string{"+"}, Description: "expand", Handler: func() error { d.mode = d.mode.Next(); return nil }},
		Binding{Keys: []string{"_"}, Description: "shrink", Handler: func() error { d.mode = d.mode.Prev(); return nil }},
		// >, <, p, m, z, Z: annotation edits, reachable from any panel
		// whose Selected() resolves to a project (see selectedRow). Not
		// DisplayOnScreen — like @, present and real but not important
		// enough to spend bottom-bar space on every frame; the ? screen
		// lists them regardless (HelpSections ignores DisplayOnScreen).
		Binding{Keys: []string{">"}, Description: "priority up", Handler: func() error { d.bumpPriority(1); return nil }},
		Binding{Keys: []string{"<"}, Description: "priority down", Handler: func() error { d.bumpPriority(-1); return nil }},
		Binding{Keys: []string{"p"}, Description: "pin", Handler: func() error { d.togglePin(); return nil }},
		Binding{Keys: []string{"m"}, Description: "note", Handler: func() error { d.startMemo(); return nil }},
		// z/Z deliberately never call UndoStack.Push themselves — see
		// applyUndo/applyRedo's own doc comments and undo.go's: recording
		// the reversal as a new edit would trap the user in a two-state
		// loop with no way further back.
		Binding{Keys: []string{"z"}, Description: "undo", Handler: func() error { d.applyUndo(); return nil }},
		Binding{Keys: []string{"Z"}, Description: "redo", Handler: func() error { d.applyRedo(); return nil }},
	)
	// o, O, and r hand off to cmux — see cmuxlink's own doc comment: this
	// package owns no process of its own, cmux does. Registered only when
	// cmux is actually on PATH (cmuxlink.Available) and -no-cmux was not
	// given (d.noCmux), not disabled-with-an-error: the bottom bar and the
	// ? screen both generate from exactly this BindingSet, so a key that
	// cannot work — or that the operator explicitly asked to suppress —
	// must never be advertised in the first place (see this task's own
	// brief).
	if !d.noCmux && cmuxlink.Available() {
		bs = append(bs,
			Binding{Keys: []string{"o"}, Description: "open in cmux", Handler: d.openInCmux},
			Binding{Keys: []string{"O"}, Description: "new workspace", Handler: d.newCmuxWorkspace},
			Binding{Keys: []string{"r"}, Description: "resume session", Handler: d.resumeInCmux},
		)
	}
	bs = append(bs,
		Binding{Keys: []string{"/"}, Description: "search", DisplayOnScreen: true, Handler: func() error { d.startSearch(); return nil }},
		Binding{Keys: []string{"Ctrl+S"}, Description: "filter", DisplayOnScreen: true, Handler: func() error { d.startFilter(); return nil }},
		// ? is the escape hatch: DisplayOnScreen so footerText's
		// globalBarKeys feeds it to the bottom bar as the one field
		// StatusBar guarantees at any width (see globalBarKeys' own doc
		// comment — it relies on ? being declared last among this set's
		// DisplayOnScreen entries, right before @, to land in that
		// protected tail position). HelpSections' own "Navigation" section
		// also lists it unconditionally, the same way it lists every chrome
		// key here regardless of DisplayOnScreen.
		Binding{Keys: []string{"?"}, Description: "keybindings", DisplayOnScreen: true, Handler: func() error { d.toggleHelp(); return nil }},
		// @ is deliberately not DisplayOnScreen: it is exactly the kind of
		// key ? exists to surface — present, real, but not important enough
		// to spend bottom-bar space on every frame.
		Binding{Keys: []string{"@"}, Description: "log", Handler: func() error { d.toggleLog(); return nil }},
		// : is the third layer this task's own brief describes: the bottom
		// bar advertises a handful of bindings, ? lists everything bound,
		// and this reaches everything at all — including the actions in
		// extraKeys() below that were never given a key at all. Not
		// DisplayOnScreen for the same reason @ is not: real, but not
		// important enough to spend bottom-bar space on every frame.
		Binding{Keys: []string{":"}, Description: "command palette", Handler: func() error { d.openPalette(); return nil }},
	)
	return bs
}

// bindingScope names one BindingSet source — the walk both
// reachability_test.go's own dead-key guard and the command palette need:
// "what can this board possibly do, everywhere, regardless of what has
// focus right now." Promoted here, as a *dashboard method rather than left
// inside reachability_test.go's own declaredKeyOwners, because the palette
// is a second, production-side consumer of exactly the same walk — see
// palette.go's own doc comment on why a rule that already lived in two
// places (reachability_test.go's walk and HelpSections' per-frame "Local"
// grouping) should not grow a third, independent copy here.
type bindingScope struct {
	Name string
	Set  BindingSet
}

// allBindingScopes is every BindingSet this package declares except the
// search/filter prompt's own (which only exists once "/" or Ctrl+S is
// pressed, and whose three named keys — Backspace, Enter, Esc — are not
// meaningful as palette entries; reachability_test.go's declaredKeyOwners
// still collects prompt.Bindings() directly, on its own, for that guard's
// purposes).
func (d *dashboard) allBindingScopes() []bindingScope {
	scopes := []bindingScope{
		{"GlobalKeys", GlobalKeys},
		{"chromeKeys", d.chromeKeys()},
		{"extraKeys", d.extraKeys()},
	}
	for _, ctx := range d.layout.Sides() {
		scopes = append(scopes, bindingScope{ctx.Key() + ".Bindings()", ctx.Bindings()})
	}
	scopes = append(scopes, bindingScope{d.main.Key() + ".Bindings()", d.main.Bindings()})
	return scopes
}

// extraKeys are real actions reachable only by name, through the command
// palette — never through a declared key at all. This is deliberately kept
// separate from chromeKeys() rather than folded into it: refreshHelp feeds
// chromeKeys() to HelpSections as the "Navigation" section, and the ?
// screen's own promise is "everything bound" (see chromeKeys' and
// HelpSections' own doc comments) — a keyless entry belongs only on the
// escape hatch built for exactly that, not folded silently into a screen
// whose whole point is showing what key does what.
func (d *dashboard) extraKeys() BindingSet {
	return BindingSet{
		{Description: "reload board", Handler: d.reloadBoard},
	}
}

// reloadBoard asks the live feed to recompute right now rather than waiting
// for its own next tick — the one real, useful action this board has that
// genuinely has no key. d.feed already keeps the board current on its own
// (see feed.go's own doc comment on Feed and pumpFeed below), so a dedicated
// key is not worth it (a forced rescan is not needed often enough to spend
// bottom-bar or ? space on), but it is also not worth being unreachable —
// which is exactly the case the command palette exists to cover.
//
// Fire-and-forget by construction: Feed.Refresh has no synchronous return
// (see its own doc comment — the source of truth is now push-based, through
// Snapshots(), not pull), so this can only ask and log that it asked; the
// actual update, if anything changed, arrives through the same
// applyFeedSnapshot path every other tick does.
//
// Nil-guarded the same way every annots/undo-touching Handler in this file
// already is: d.feed is only assigned by Run (see its own wiring), so a
// dashboard built directly via newDashboard, as every test in this package
// does unless it sets d.feed itself, leaves this a safe no-op.
func (d *dashboard) reloadBoard() error {
	if d.feed == nil {
		return nil
	}
	d.feed.Refresh()
	d.log.Add("scan", fmt.Sprintf("reload requested (%s)", d.feed.Source()))
	return nil
}

// searchTarget is implemented by every side panel (via the shared *list
// methods — see panel_list.go): what "/" needs to run a live,
// row-preserving search against whichever panel is focused when it starts,
// and what n/N and the cyan border in paintBorders need afterward.
type searchTarget interface {
	Context
	SearchRows() []string
	setSearching(s Search, confirmed bool)
	clearSearching()
	SearchConfirmed() bool
	SearchStatusText() string
	resyncSearch(rows []string)
}

// startSearch is "/": it only does anything when the currently focused
// context is a searchTarget (one of the four side panels, never the main
// panel or an already-open prompt), and hands modal focus to a prompt whose
// every keystroke re-runs NewSearch against that one target — never
// removing a row, per search.go's own doc comment.
func (d *dashboard) startSearch() {
	target, ok := d.layout.Focused().(searchTarget)
	if !ok {
		return
	}
	d.prompt = newPrompt("/", func(term string) {
		target.setSearching(NewSearch(term, target.SearchRows()), false)
	}, func(term string) {
		target.setSearching(NewSearch(term, target.SearchRows()), true)
		d.log.Add("search", fmt.Sprintf("%q on %s", term, target.Key()))
		d.layout.ClearModal()
		d.prompt = nil
	}, func() {
		target.clearSearching()
		d.layout.ClearModal()
		d.prompt = nil
	})
	d.layout.SetModal(d.prompt)
}

// startFilter is Ctrl+S: unlike search it has no live onChange — only the
// confirmed term, on Enter, ever reaches Filter (see panel_projects.go's
// Render), which is what actually removes rows and shrinks "X of N".
//
// Scoped to the Projects panel alone, not whichever panel is focused: it is
// the one panel search.go's own filter field was added to for this task.
func (d *dashboard) startFilter() {
	d.prompt = newPrompt("filter: ", nil, func(term string) {
		d.projects.filter = term
		if term == "" {
			d.log.Add("filter", "cleared")
		} else {
			d.log.Add("filter", fmt.Sprintf("%q on projects", term))
		}
		d.layout.ClearModal()
		d.prompt = nil
	}, func() {
		d.layout.ClearModal()
		d.prompt = nil
	})
	d.layout.SetModal(d.prompt)
}

// selectedRow resolves whichever project the currently focused (or, while a
// modal prompt has focus, the underlying) panel points at — the same
// resolution resolveMain and syncTasksProject already perform for the same
// reason: Sessions.Selected() returns a session's CWD rather than a project
// path (see its own doc comment), so rowBySessionCWD is tried as a fallback.
// Returns false when nothing meaningful is selected (an empty board, or the
// main panel, which reflects rather than selects).
func (d *dashboard) selectedRow() (state.Row, bool) {
	selected := d.layout.Underlying().Selected()
	if selected == "" {
		return state.Row{}, false
	}
	if row, ok := rowByPath(d.snap.Rows, selected); ok {
		return row, true
	}
	return rowBySessionCWD(d.snap.Rows, selected)
}

// rowLister is implemented by every side panel whose Render walks an
// ordered, annotation-dependent []state.Row — Attention (rowsFor wraps
// s.Attention(), whose sort ranks pinned above priority above severity) and
// Projects (rowsFor wraps s.Active()/s.Rows plus its own filter, sorted the
// same way minus severity). Sessions is deliberately not one of these: it
// never sorts by annotation state at all (sortSessions ranks by
// session.Urgency and recency only), so its cursor never goes stale across a
// single in-place annotation edit — reselectAfterEdit's own narrower case,
// the only thing this interface still covers. A live tick can still reorder
// Sessions (LastEventTS and Urgency both move without any keypress) — that
// wholesale-replacement case is cursorPanel's, below, not this one's.
type rowLister interface {
	Context
	rowsFor(state.Snapshot) []state.Row
	SetCursor(int)
}

// cursorPanel is implemented by every side panel whose selection needs to
// survive a wholesale snapshot replacement (a live tick, or reloadBoard) —
// every rowLister (Attention, Projects — see rowLister's own doc comment)
// plus Sessions, whose rows are live sessions rather than state.Row and so
// are identified by CWD instead of Path (see Sessions.Selected's own doc
// comment for why). Tasks is not one either, for the same reason rowLister
// excludes it: it tracks a single project's own task rows via SetProject,
// not a snapshot-wide sorted list.
type cursorPanel interface {
	Context
	rowKeys(state.Snapshot) []string
	SetCursor(int)
}

// hoverable is implemented by every side panel — RowAtOffset and SetCursor
// both live on the embedded list (panel_list.go), so all four satisfy this
// automatically. Used to let a mouse hover move a panel's own cursor the
// same way j/k or n/N already do, without the mouse-handling code needing
// to know which concrete panel type is currently focused.
type hoverable interface {
	Context
	RowAtOffset(offset int) (int, bool)
	SetCursor(int)
}

// reselectAfterEdit keeps the currently focused (or, under a modal prompt,
// underlying) panel's cursor on the same project after an annotation edit
// that may have just moved it — priority and pin both feed SortRows/
// SortRowsByRecency, and snooze feeds Attention's own filter. Without this,
// pressing ">" twice in a row bumps two different projects the instant the
// first bump promotes its row past the cursor's fixed numeric index: caught
// driving the real board in tmux (see this task's own report), not by any
// unit test, the same way the four dead-key bugs elsewhere in this plan
// were only ever caught by hand.
//
// A no-op when the focused panel is not a rowLister (Sessions, Tasks, Main)
// or when path no longer appears at all (snoozed out of Attention, say) —
// the cursor is left exactly where clamp would have put it regardless.
func (d *dashboard) reselectAfterEdit(path string) {
	if path == "" {
		return
	}
	rl, ok := d.layout.Underlying().(rowLister)
	if !ok {
		return
	}
	for i, row := range rl.rowsFor(d.snap) {
		if row.Path == path {
			rl.SetCursor(i)
			return
		}
	}
}

// capturePositions reads every cursorPanel panel's currently selected key
// (a project path for Attention/Projects, a session CWD for Sessions) — not
// just whichever one is focused — before d.snap is about to be replaced
// wholesale. applySnapshot is the only caller.
func (d *dashboard) capturePositions() map[string]string {
	positions := make(map[string]string)
	for _, ctx := range d.layout.Sides() {
		if cp, ok := ctx.(cursorPanel); ok {
			positions[cp.Key()] = cp.Selected()
		}
	}
	return positions
}

// restorePositions is capturePositions' other half: for every cursorPanel
// panel that had a real selection, find that same key in d.snap (already
// replaced by the time this runs) and point that panel's cursor back at it.
// A key that no longer appears — the project was removed, or
// filtered/snoozed out by the new snapshot, or the session ended — is left
// exactly where clamp would put it, the same graceful degradation
// reselectAfterEdit already relies on.
func (d *dashboard) restorePositions(positions map[string]string) {
	for _, ctx := range d.layout.Sides() {
		cp, ok := ctx.(cursorPanel)
		if !ok {
			continue
		}
		key := positions[cp.Key()]
		if key == "" {
			continue
		}
		for i, k := range cp.rowKeys(d.snap) {
			if k == key {
				cp.SetCursor(i)
				break
			}
		}
	}
}

// applySnapshot replaces d.snap wholesale and keeps every cursorPanel
// panel's cursor on the row it was on, identified by key rather than by
// index — reloadBoard and every tick from d.feed both go through this.
//
// This generalizes what reselectAfterEdit already does for a single
// in-place annotation edit on the currently focused panel: a wholesale
// replacement can reorder or drop rows in every panel at once, not just the
// one the user happens to be looking at, so this restores all of them —
// Sessions included, whose own sort (session.Urgency, then LastEventTS) can
// reorder its rows on every single tick with zero keypress involved, unlike
// Attention/Projects which only reorder on an annotation edit. Without it a
// live board that reorders rows out from under a fixed cursor index
// silently moves the user's attention to a different project (or session)
// than the one they were looking at — the exact bug an earlier task shipped
// for a single keypress (bumping a priority moved the row, the cursor
// stayed at a fixed index, and successive presses silently edited different
// projects — caught only by driving the real board, not by any test), which
// a background tick that fires every second without any keypress at all
// would otherwise repeat far more often. See this task's own report.
func (d *dashboard) applySnapshot(snap state.Snapshot) {
	positions := d.capturePositions()
	d.snap = snap
	d.restorePositions(positions)
	d.resyncSearches()
}

// resyncSearches keeps every panel's confirmed search (if any) accurate
// after a wholesale snapshot replacement — see resyncSearch's own doc
// comment on panel_list.go's list for why this is a separate concern from
// cursor position.
//
// A cursorPanel (Attention, Projects, Sessions — see that interface's own
// doc comment) gets rowKeys(d.snap) instead of SearchRows(): d.snap was
// just replaced above, but SearchRows() is backed by each panel's own
// cached row/session field, which only Render populates — and Render for
// this new snapshot has not run yet at this point in applySnapshot; it
// runs later, once this same Draw pass reaches setPanelContent. Calling
// SearchRows() here would resync against the very same stale, pre-reorder
// rows the search was already frozen against, silently defeating the
// entire fix. rowKeys(d.snap) is the fresh row order restorePositions
// above already used for the identical reason. Tasks (searchTarget but not
// cursorPanel — see rowLister's own doc comment on why) keeps using
// SearchRows(), its only row source; its own rows come from SetProject
// (syncTasksProject, run later in the same Draw pass, not from d.snap
// directly), so it is not exposed to this particular staleness.
func (d *dashboard) resyncSearches() {
	for _, ctx := range d.layout.Sides() {
		st, ok := ctx.(searchTarget)
		if !ok {
			continue
		}
		rows := st.SearchRows()
		if cp, ok := ctx.(cursorPanel); ok {
			rows = cp.rowKeys(d.snap)
		}
		st.resyncSearch(rows)
	}
}

// applyFeedSnapshot is what every value from d.feed's own Snapshots()
// channel does once it reaches the UI goroutine via pumpFeed's
// QueueUpdateDraw call.
//
// It skips entirely while any modal has focus (search/filter prompt, help,
// the palette, or a confirm overlay — d.layout.Modal() != nil, the same
// guard every modal-opening path in this file already uses). This is
// deliberate, not incidental: confirmModal's own onYes closures
// (openInCmux/newCmuxWorkspace/resumeInCmux) capture the selected row and
// its resolved filesystem path at the moment Confirm opens, not at Enter.
// That was safe before this task only because every other path that
// replaces d.snap is itself a keypress gated behind the same Modal() != nil
// check — a confirm already open blocks a second one from opening. A
// background tick is not a keypress and does not go through that gate on
// its own, so without this skip a user could open "new workspace", wait
// while a tick renames, removes, or reorders the row underneath, and press
// Enter against a project that no longer matches what they confirmed
// against. Skipping the tick here — rather than re-resolving the row at
// Enter — was chosen because it is the smaller, already-established idiom
// (everything else that can disturb d.snap already respects this same
// guard) and because it has the added benefit of never reordering a row out
// from under an in-progress search or filter either — the prompt itself is
// a modal for as long as either is being composed. It does not protect a
// confirmed search: confirming closes the prompt and clears the modal, so
// every tick after that point runs applySnapshot normally, same as any
// other panel state. That case is handled separately, by
// applySnapshot's own resyncSearch step (panel_list.go), which keeps a
// confirmed search's Matches/Current accurate against whatever rows the new
// snapshot produces. The cost is a board that can go briefly stale while a
// modal is open; the next tick (or the tick that was skipped) catches it up
// the moment the modal closes, since Feed never stops producing merely
// because this method chose not to apply one.
func (d *dashboard) applyFeedSnapshot(snap state.Snapshot) {
	if d.layout.Modal() != nil {
		return
	}
	d.applySnapshot(snap)
	d.log.Add("scan", fmt.Sprintf("updated %d project(s), %d session(s) (%s)", len(snap.Rows), len(snap.Sessions), d.feed.Source()))
}

// pumpFeed relays feed's own Snapshots() to the UI goroutine for the life of
// the dashboard. It never touches d directly — tview is not thread-safe,
// and this tick is the first background writer this board has ever had —
// every snapshot instead goes through app.QueueUpdateDraw, which runs
// applyFeedSnapshot on tview's own event goroutine, serialized with every
// keypress the same way redraw already is.
//
// stop exists only to bound the one hazard QueueUpdateDraw itself does not
// guard against: once Application.Run's own event loop has broken (Stop was
// called — "q", Ctrl+C, or the palette's quit), nothing ever drains its
// internal update channel again, and a QueueUpdateDraw call landing after
// that point blocks forever. Run's own wiring closes stop only once
// app.Run() has already returned, so by construction this can race at most
// one single in-flight enqueue attempt, never repeat, and never stop
// pumpFeed itself from returning promptly: the possibly-stuck goroutine
// that one attempt leaves behind is abandoned, not waited on, and the
// process exits shortly after Run's own caller does regardless.
func (d *dashboard) pumpFeed(app *tview.Application, feed Feed, stop <-chan struct{}) {
	for {
		select {
		case <-stop:
			return
		case snap, ok := <-feed.Snapshots():
			if !ok {
				return
			}
			queued := make(chan struct{})
			go func() {
				app.QueueUpdateDraw(func() { d.applyFeedSnapshot(snap) })
				close(queued)
			}()
			select {
			case <-queued:
			case <-stop:
				return
			}
		}
	}
}

// setRowAnnotation updates path's Annotation in the live snapshot in place,
// so the very next frame's Render (Attention's snooze filter, SortRows'
// pin/priority ranking) reflects the edit immediately, without waiting for
// d.feed's own next tick to notice the annotation store changed.
func (d *dashboard) setRowAnnotation(path string, a model.Annotation) {
	for i := range d.snap.Rows {
		if d.snap.Rows[i].Path == path {
			d.snap.Rows[i].Annotation = a
			return
		}
	}
}

// applyAnnotation is the one path every priority/pin/snooze/note edit goes
// through: persist to the store, record the reversible edit on the undo
// stack, update the live snapshot, and log it. A no-op (before == after,
// e.g. > at the priority ceiling) does none of those — nothing changed, so
// there is nothing to undo and nothing worth a log line.
//
// z and Z never call this: they apply a change the undo stack already holds
// and must not record a second edit for it (see applyUndo/applyRedo).
func (d *dashboard) applyAnnotation(path string, before, after model.Annotation, verb string) {
	if before == after {
		return
	}
	if err := d.annots.Set(path, after); err != nil {
		d.log.Add("annot", fmt.Sprintf("%s failed for %s: %v", verb, path, err))
		return
	}
	d.undo.Push(path, before, after)
	d.setRowAnnotation(path, after)
	d.reselectAfterEdit(path)
	d.log.Add("annot", fmt.Sprintf("%s %s", verb, path))
}

// bumpPriority is ">" (delta 1) and "<" (delta -1): the selected project's
// Priority, clamped to [0, 3] per the brief.
func (d *dashboard) bumpPriority(delta int) {
	if d.annots == nil {
		return
	}
	row, ok := d.selectedRow()
	if !ok {
		return
	}
	before := d.annots.Get(row.Path)
	after := before
	after.Priority += delta
	if after.Priority > 3 {
		after.Priority = 3
	} else if after.Priority < 0 {
		after.Priority = 0
	}
	d.applyAnnotation(row.Path, before, after, "priority")
}

// togglePin is "p": flip the selected project's Pinned flag.
func (d *dashboard) togglePin() {
	if d.annots == nil {
		return
	}
	row, ok := d.selectedRow()
	if !ok {
		return
	}
	before := d.annots.Get(row.Path)
	after := before
	after.Pinned = !after.Pinned
	d.applyAnnotation(row.Path, before, after, "pin")
}

// startMemo is "m": a one-line prompt for the selected project's Note,
// reusing the same modal prompt mechanism "/" and Ctrl+S already use (see
// prompt.go and startSearch/startFilter above) rather than building a
// second text-entry mechanism. Typing "q" while composing lands as a
// character, not a quit, through the same textInput catch-all in handleKey
// that already proves this for search and filter.
func (d *dashboard) startMemo() {
	if d.annots == nil {
		return
	}
	row, ok := d.selectedRow()
	if !ok {
		return
	}
	path := row.Path
	d.prompt = newPrompt("note: ", nil, func(term string) {
		d.layout.ClearModal()
		d.prompt = nil
		before := d.annots.Get(path)
		after := before
		after.Note = term
		d.applyAnnotation(path, before, after, "note")
	}, func() {
		d.layout.ClearModal()
		d.prompt = nil
	})
	d.layout.SetModal(d.prompt)
}

// startSnooze is Attention's own "s" (wired via onSnooze in newDashboard —
// see panel_attention.go): a small prompt for a day count, applied as
// SnoozeUntil = now + days*86400. A blank, non-numeric, or negative entry
// cancels rather than guessing at what was meant.
func (d *dashboard) startSnooze() {
	if d.annots == nil {
		return
	}
	row, ok := d.selectedRow()
	if !ok {
		return
	}
	path := row.Path
	d.prompt = newPrompt("snooze (days): ", nil, func(term string) {
		d.layout.ClearModal()
		d.prompt = nil
		days, err := strconv.Atoi(strings.TrimSpace(term))
		if err != nil || days < 0 {
			d.log.Add("annot", fmt.Sprintf("snooze cancelled: %q is not a non-negative day count", term))
			return
		}
		before := d.annots.Get(path)
		after := before
		after.SnoozeUntil = time.Now().Unix() + int64(days)*86400
		d.applyAnnotation(path, before, after, fmt.Sprintf("snooze %dd", days))
	}, func() {
		d.layout.ClearModal()
		d.prompt = nil
	})
	d.layout.SetModal(d.prompt)
}

// applyUndo is "z": pop the most recent edit off the stack and restore the
// value it had before that edit. It calls Set directly and never Push —
// Push would record the reversal itself as a new edit, trapping the user in
// a two-state loop with no way further back (see undo.go's own doc comment
// and this task's brief).
func (d *dashboard) applyUndo() {
	if d.annots == nil || d.undo == nil {
		return
	}
	c, ok := d.undo.Undo()
	if !ok {
		d.log.Add("annot", "nothing to undo")
		return
	}
	if err := d.annots.Set(c.Path, c.Value); err != nil {
		d.log.Add("annot", fmt.Sprintf("undo failed for %s: %v", c.Path, err))
		return
	}
	d.setRowAnnotation(c.Path, c.Value)
	d.reselectAfterEdit(c.Path)
	d.log.Add("annot", fmt.Sprintf("undo %s", c.Path))
}

// applyRedo is "Z": the mirror of applyUndo — re-apply the value an undo
// just reversed. Same rule: Set only, never Push.
func (d *dashboard) applyRedo() {
	if d.annots == nil || d.undo == nil {
		return
	}
	c, ok := d.undo.Redo()
	if !ok {
		d.log.Add("annot", "nothing to redo")
		return
	}
	if err := d.annots.Set(c.Path, c.Value); err != nil {
		d.log.Add("annot", fmt.Sprintf("redo failed for %s: %v", c.Path, err))
		return
	}
	d.setRowAnnotation(c.Path, c.Value)
	d.reselectAfterEdit(c.Path)
	d.log.Add("annot", fmt.Sprintf("redo %s", c.Path))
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

// toggleHelp is "?" outside the help screen itself: open it if it is
// closed, close it if it is open — the same single-key toggle "@" uses for
// the log panel below.
func (d *dashboard) toggleHelp() {
	if d.helpOpen {
		d.closeHelp()
		return
	}
	d.openHelp()
}

// openHelp gives d.help Layout's modal focus (see Layout.SetModal's own doc
// comment: "takes focus ahead of sides/main entirely") and shows the help
// page on top of the board — the same two-part mechanism startSearch/
// startFilter already use for the "/" and Ctrl+S prompt, except this one
// also needs the *visual* overlay Pages provides, since unlike the prompt
// (drawn inline in the footer — see prompt.go) the help screen genuinely
// covers the whole terminal.
func (d *dashboard) openHelp() {
	d.helpOpen = true
	d.helpScroll = 0
	d.layout.SetModal(d.help)
	d.pages.ShowPage(pageHelp)
}

// closeHelp is the reverse: release modal focus back to whatever side or
// main panel had it (Layout.ClearModal's own doc comment) and hide the help
// page so the board underneath shows through again.
func (d *dashboard) closeHelp() {
	d.helpOpen = false
	d.layout.ClearModal()
	d.pages.HidePage(pageHelp)
}

// openPalette is ":": build this frame's full action list from every scope
// allBindingScopes walks, hand *palette itself (not the *prompt it composes
// internally — see palette.go's own doc comment) modal focus, and show the
// overlay page on top of the board.
//
// Guarded by d.layout.Modal() != nil so ":" pressed while the search/filter
// prompt or the help screen is already open does nothing rather than
// silently stealing modal focus out from under it — startSearch and
// startFilter get the equivalent protection incidentally, via their own
// Focused().(searchTarget) type assertion failing while help or the prompt
// itself has focus; openPalette needs nothing from Focused() at all, so
// without an explicit check here it would have no such protection.
func (d *dashboard) openPalette() {
	if d.layout.Modal() != nil {
		return
	}

	sets := make([]BindingSet, 0, len(d.layout.Sides())+3)
	for _, scope := range d.allBindingScopes() {
		set := scope.Set
		if scope.Name == "GlobalKeys" {
			set = d.withQuitHandler(set)
		}
		sets = append(sets, set)
	}
	entries := runnablePaletteEntries(PaletteEntries(sets...))

	d.palette = newPalette(entries, d.runPaletteEntry, d.closePalette)
	d.layout.SetModal(d.palette)
	d.pages.ShowPage(pagePalette)
}

// closePalette is the reverse: release modal focus and hide the overlay
// page, the same two-part mechanism closeHelp already uses for help.
func (d *dashboard) closePalette() {
	d.layout.ClearModal()
	d.pages.HidePage(pagePalette)
	d.palette = nil
}

// runPaletteEntry is what Enter inside the palette actually does: close the
// overlay first, then run the entry's Handler. Close-then-run, never the
// reverse — an entry whose own Handler opens another modal (e.g. "search")
// must land with that modal still active once this returns, and closing
// afterward would immediately tear it back down again via the same
// d.layout.ClearModal() closePalette itself calls.
func (d *dashboard) runPaletteEntry(e PaletteEntry) {
	d.closePalette()
	if e.Handler == nil {
		return
	}
	if err := e.Handler(); err != nil {
		d.log.Add("palette", fmt.Sprintf("%s failed: %v", e.Label, err))
		return
	}
	d.log.Add("palette", fmt.Sprintf("ran %q", e.Label))
}

// runnablePaletteEntries drops every entry whose Handler is nil: the four
// side panels each declare "down"/"up" with Handler left nil on purpose
// (see moveFocused's own doc comment — real key routing reaches them
// through handleKey's mover fallback, never by calling Handler directly),
// and the palette has no focused-panel context to move a cursor on, so
// running one of these here could only ever close the overlay and do
// nothing else. PaletteEntries itself must not filter these — it is fed
// fixtures with nil Handler by its own test (palette_test.go) that still
// expect them counted — so this runs only here, once, over the flattened
// result the real board actually shows.
func runnablePaletteEntries(entries []PaletteEntry) []PaletteEntry {
	out := make([]PaletteEntry, 0, len(entries))
	for _, e := range entries {
		if e.Handler != nil {
			out = append(out, e)
		}
	}
	return out
}

// withQuitHandler returns a copy of GlobalKeys with a real Handler wired in
// for whatever handleKey's own GlobalKeys loop leaves nil (see
// context.go's own doc comment on "quit": "Handler is left nil: wiring it
// needs the *tview.Application to stop, which this package does not
// construct yet" — by the time app.go exists, it does). That loop stops the
// application directly rather than by calling Binding.Handler at all, so
// runnablePaletteEntries' own filter would otherwise drop "quit" from the
// palette entirely — the one GlobalKeys entry a user is genuinely likely to
// try running by name. Copies rather than mutates: GlobalKeys is a shared
// package-level var every other file and test in this package also reads.
func (d *dashboard) withQuitHandler(set BindingSet) BindingSet {
	out := make(BindingSet, len(set))
	copy(out, set)
	for i := range out {
		if out[i].Handler == nil {
			out[i].Handler = func() error {
				if d.app != nil {
					d.app.Stop()
				}
				return nil
			}
		}
	}
	return out
}

// scrollHelp is helpScreen's own MoveDown/MoveUp, reached through
// moveFocused's mover fallback exactly the way every list panel's j/k
// already is. It only adjusts the offset; refreshHelp clamps it once the
// real line count for the current frame is known (list.clamp's own idiom).
func (d *dashboard) scrollHelp(delta int) {
	d.helpScroll += delta
	if d.helpScroll < 0 {
		d.helpScroll = 0
	}
}

// refreshHelp fills d.helpView for one frame: every declared binding,
// grouped by HelpSections into Local (the panel help was opened over —
// Layout.Underlying, not Focused, so this stays correct even though the
// help screen itself now holds Focused()), Global (GlobalKeys), and
// Navigation (chromeKeys() — the exact enumeration Task 15's reachability
// test already walks; see this task's own report for why that was reused
// as-is rather than re-derived here).
//
// outerW/outerH are the full pages rect: the help screen is a genuine
// full-screen overlay, borders included, not sized like a side panel.
func (d *dashboard) refreshHelp(outerW, outerH int) {
	innerW, innerH := outerW-2, outerH-2
	if innerW < 0 {
		innerW = 0
	}
	if innerH < 0 {
		innerH = 0
	}

	sections := HelpSections(d.layout.Underlying().Bindings(), GlobalKeys, d.chromeKeys())
	lines := helpLines(sections, innerW)

	maxScroll := len(lines) - innerH
	if maxScroll < 0 {
		maxScroll = 0
	}
	if d.helpScroll > maxScroll {
		d.helpScroll = maxScroll
	}

	d.helpView.SetTitle("Keybindings  (Esc/?/q close, j/k scroll)")
	d.helpView.SetText(strings.Join(lines, "\n"))
	d.helpView.ScrollTo(d.helpScroll, 0)
}

// refreshPalette fills d.paletteView for one frame and sizes the two
// Flexes that center it: paletteRow's own fixed height to exactly the
// content about to be drawn (query line plus however many filtered entries
// fit), paletteCol's fixed width to paletteWidth, both clamped down for a
// narrow or short terminal. Runs from redraw, the same before-draw timing
// refreshHelp already relies on — before tview's own Flex.Draw walks these
// two Flexes and actually applies the sizes ResizeItem just set (see
// app.go's own redraw doc comment on why totalW/totalH are read off
// d.pages rather than d.root).
//
// list.clamp (panel_list.go) does the cursor/scroll bookkeeping — the same
// "adjust freely, clamp at render time" call every side panel's own Render
// already makes — via the list palette itself embeds (see palette.go).
func (d *dashboard) refreshPalette(totalW, totalH int) {
	p := d.palette
	if p == nil {
		return
	}

	width := paletteWidth
	if avail := totalW - 4; width > avail {
		width = avail
	}
	if width < 12 {
		width = 12
	}
	innerW := width - 2
	if innerW < 0 {
		innerW = 0
	}

	maxRows := paletteMaxRows
	if avail := totalH - 6; maxRows > avail {
		maxRows = avail
	}
	if maxRows < 1 {
		maxRows = 1
	}
	p.clamp(len(p.filtered), maxRows)

	lines := make([]string, 0, maxRows+1)
	lines = append(lines, render.Pad(p.query.Line(), innerW))
	if len(p.filtered) == 0 {
		lines = append(lines, render.Pad("  no matches", innerW))
	} else {
		end := p.top + maxRows
		if end > len(p.filtered) {
			end = len(p.filtered)
		}
		for i := p.top; i < end; i++ {
			e := p.filtered[i]
			marker := "  "
			if i == p.cursor {
				marker = "> "
			}
			line := marker + e.Label
			if len(e.Keys) > 0 {
				line += "  (" + strings.Join(e.Keys, "/") + ")"
			}
			lines = append(lines, render.Pad(line, innerW))
		}
	}

	height := len(lines) + 2
	if avail := totalH - 2; height > avail {
		height = avail
	}
	if height < 3 {
		height = 3
	}

	d.paletteRow.ResizeItem(d.paletteView, height, 0)
	d.paletteCol.ResizeItem(d.paletteRow, width, 0)

	d.paletteView.SetTitle(p.Title())
	d.paletteView.SetText(strings.Join(lines, "\n"))
}

// Confirm opens the small centered "are you sure" overlay: title is the
// action's name (also NeedsConfirmation's own key into unconfirmed — see
// modal.go), question is the one line shown under it, and onYes runs once
// enter confirms — never on esc, which only closes the overlay.
//
// Guarded by d.layout.Modal() != nil the same way openPalette already is:
// pressing O or r while some other modal already has focus (search, help,
// the palette, or a confirm already open) must not steal focus out from
// under it.
func (d *dashboard) Confirm(title, question string, onYes func() error) {
	if d.layout.Modal() != nil {
		return
	}
	c := &confirmModal{title: title, question: question}
	c.onYes = onYes
	c.onDone = d.closeConfirm
	d.confirm = c
	d.layout.SetModal(c)
	d.pages.ShowPage(pageConfirm)
}

// closeConfirm is the reverse of Confirm: release modal focus and hide the
// overlay page, the same two-part mechanism closeHelp/closePalette already
// use.
func (d *dashboard) closeConfirm() {
	d.layout.ClearModal()
	d.pages.HidePage(pageConfirm)
	d.confirm = nil
}

// refreshConfirm fills d.confirmView for one frame and sizes confirmRow/
// confirmCol to fit exactly a title, a blank separator, the question line,
// and a one-line hint — never a scrolling list, so unlike refreshPalette
// this has no cursor or filtered-count math to redo per frame.
func (d *dashboard) refreshConfirm(totalW, totalH int) {
	c := d.confirm
	if c == nil {
		return
	}

	width := confirmWidth
	if avail := totalW - 4; width > avail {
		width = avail
	}
	if width < 12 {
		width = 12
	}
	innerW := width - 2
	if innerW < 0 {
		innerW = 0
	}

	lines := []string{
		render.Pad(c.question, innerW),
		render.Pad("", innerW),
		render.Pad("enter confirm   esc cancel", innerW),
	}

	height := len(lines) + 2
	if avail := totalH - 2; height > avail {
		height = avail
	}
	if height < 3 {
		height = 3
	}

	d.confirmRow.ResizeItem(d.confirmView, height, 0)
	d.confirmCol.ResizeItem(d.confirmRow, width, 0)

	d.confirmView.SetTitle(c.title)
	d.confirmView.SetText(strings.Join(lines, "\n"))
}

// runCmuxLogged runs one cmux command through d.runCmux, logging both the
// attempt and its outcome — the brief's own rule for these keys: a cmux call
// starts a process on the user's machine, and that is never silent either
// way. An error lands in the log and the footer's own flash message, never
// in a modal — the failure is not important enough to block on, only to
// know about.
func (d *dashboard) runCmuxLogged(label string, args []string) error {
	d.log.Add("cmux", label)
	if err := d.runCmux(args); err != nil {
		d.log.Add("cmux", fmt.Sprintf("%s failed: %v", label, err))
		d.flash = fmt.Sprintf("cmux: %v", err)
		return err
	}
	d.log.Add("cmux", label+" done")
	d.flash = ""
	return nil
}

// resolveProjectPath turns a row's path into a real filesystem path cmux can
// open: joined with root first when it is relative — state.Row.Path is
// relative to the board's -root, the same convention
// internal/board/build.go's own model.Project.Path already follows
// (`filepath.Join(root, filepath.FromSlash(pc.Path))`) — then made absolute
// and, best-effort, symlink-resolved (falling back to the plain absolute
// path when EvalSymlinks fails, e.g. a path that does not exist on this
// machine). A row.Path that already arrives absolute (every test in this
// package that builds a dashboard via newDashboard directly, never through
// Run, uses one) passes through root untouched — filepath.IsAbs is checked
// first for exactly that reason. The same normalization selfWorkspacePath
// applies to the board's own directory below, so the two are comparable.
func resolveProjectPath(root, path string) (string, error) {
	full := path
	if !filepath.IsAbs(path) {
		full = filepath.Join(root, filepath.FromSlash(path))
	}
	abs, err := filepath.Abs(full)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved, nil
	}
	return abs, nil
}

// selfWorkspacePath is the board's own process directory, normalized the
// same way resolveProjectPath normalizes a project's — used only to answer
// "is the project o is about to focus the one I am already sitting in",
// which is what rule #3 this task's own brief sets out ("the board must not
// focus its own workspace") actually requires answering. Compared by path,
// not by cmux workspace id: cmuxlink.SelfWorkspaceID reads CMUX_WORKSPACE_ID
// straight off the environment cmux already injected into this very
// process — "without asking cmux anything", per that same brief — and
// nothing in state.Row carries a workspace id to compare it against instead.
// When this process was launched from inside a project's own cmux pane (the
// way this user actually develops projstat itself), that project's row's
// path is exactly this value, and CMUX_WORKSPACE_ID is exactly that pane's
// own workspace.
func selfWorkspacePath() (string, error) {
	wd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(wd); err == nil {
		return resolved, nil
	}
	return wd, nil
}

// openInCmux is "o": move to the selected project's own cmux workspace.
// cmuxlink.OpenArgs is cmux's own "open a path" invocation — see its own
// doc comment for why that, and not the `open` subcommand, is what actually
// focuses (or creates, if none exists yet) a directory's workspace — so
// there is nothing here to decide between "select" and "create" ourselves.
// Never confirms (NeedsConfirmation("open in cmux") is false): moving focus
// is exactly the case this task's own brief carves out as safe.
func (d *dashboard) openInCmux() error {
	if !cmuxlink.Available() {
		return nil
	}
	row, ok := d.selectedRow()
	if !ok {
		return nil
	}
	abs, err := resolveProjectPath(d.projectsRoot, row.Path)
	if err != nil {
		d.log.Add("cmux", fmt.Sprintf("open failed for %s: %v", row.Path, err))
		return nil
	}
	if cmuxlink.SelfWorkspaceID() != "" {
		if self, err := selfWorkspacePath(); err == nil && self == abs {
			d.log.Add("cmux", fmt.Sprintf("already in %s's workspace", row.Name))
			return nil
		}
	}
	run := func() error { return d.runCmuxLogged("open "+row.Name, cmuxlink.OpenArgs(abs)) }
	if NeedsConfirmation("open in cmux") {
		d.Confirm("open in cmux", fmt.Sprintf("Open %s in cmux?", row.Name), run)
		return nil
	}
	return run()
}

// newCmuxWorkspace is "O": build the selected project's two-pane workspace
// (agent left, lazygit right — see cmuxlink.NewWorkspaceArgs) from scratch.
// Always confirms: "new workspace" is absent from unconfirmed (modal.go), so
// NeedsConfirmation defaults it to true — starting a workspace and two
// processes is exactly what that default exists to guard.
func (d *dashboard) newCmuxWorkspace() error {
	if !cmuxlink.Available() {
		return nil
	}
	row, ok := d.selectedRow()
	if !ok {
		return nil
	}
	abs, err := resolveProjectPath(d.projectsRoot, row.Path)
	if err != nil {
		d.log.Add("cmux", fmt.Sprintf("new workspace failed for %s: %v", row.Path, err))
		return nil
	}
	run := func() error {
		for _, args := range cmuxlink.NewWorkspaceArgs(abs, row.Name) {
			if err := d.runCmuxLogged("new workspace "+row.Name, args); err != nil {
				return err
			}
		}
		return nil
	}
	if NeedsConfirmation("new workspace") {
		d.Confirm("new workspace", fmt.Sprintf("Open a new cmux workspace for %s?", row.Name), run)
		return nil
	}
	return run()
}

// resumeInCmux is "r": reopen the selected project's live session in a new
// cmux workspace via cmuxlink.ResumeArgs. A no-op when nothing is selected
// or the selected row has no live session — there is nothing to resume, and
// this package has no "past conversation" list of its own to fall back to
// (see this task's own report).
//
// engine is hardcoded to "claude": state.Row's Session carries no engine of
// its own, and every hook this repo installs today is Claude Code's own
// (internal/hooksetup does not yet set up Codex hooks) — see this task's
// own report for the gap this leaves once a Codex-sourced Session exists.
//
// Always confirms, for the same reason newCmuxWorkspace does: "resume
// session" is absent from unconfirmed, so it defaults to asking — starting
// an agent is exactly what that default exists to guard.
func (d *dashboard) resumeInCmux() error {
	if !cmuxlink.Available() {
		return nil
	}
	row, ok := d.selectedRow()
	if !ok || row.Session == nil {
		return nil
	}
	abs, err := resolveProjectPath(d.projectsRoot, row.Path)
	if err != nil {
		d.log.Add("cmux", fmt.Sprintf("resume failed for %s: %v", row.Path, err))
		return nil
	}
	const engine = "claude"
	args, err := cmuxlink.ResumeArgs(abs, engine, row.Session.SID)
	if err != nil {
		d.log.Add("cmux", fmt.Sprintf("resume refused: %v", err))
		return nil
	}
	run := func() error { return d.runCmuxLogged("resume "+row.Name, args) }
	if NeedsConfirmation("resume session") {
		d.Confirm("resume session", fmt.Sprintf("Resume %s in a new cmux workspace?", row.Name), run)
		return nil
	}
	return run()
}

// toggleLog is "@": show or hide the command log panel. Unlike help it is
// not modal — it carries no Bindings() of its own and never takes focus, so
// whatever panel is focused keeps acting on every key exactly as before.
func (d *dashboard) toggleLog() {
	d.logVisible = !d.logVisible
}

// refreshLog fills d.logView for one frame, only while logVisible (redraw's
// own caller already guards this — see its logHeight computation): the most
// recent entries that fit the panel's inner height, oldest of those first,
// matching Log.Lines' own "oldest first" contract and Add's own doc comment
// ("the newest entry should be last" — logpanel_test.go).
func (d *dashboard) refreshLog(outerW int) {
	innerW := outerW - 2
	if innerW < 0 {
		innerW = 0
	}
	innerH := logPanelHeight - 2
	if innerH < 0 {
		innerH = 0
	}

	lines := d.log.Lines(innerW)
	if len(lines) > innerH {
		lines = lines[len(lines)-innerH:]
	}

	d.logView.SetTitle("Log")
	d.logView.SetText(strings.Join(lines, "\n"))
}

// redraw is the one place a frame gets built: it runs as tview's
// before-draw hook, after the root primitive already has this cycle's real
// screen rect (see Application.draw) and before anything is actually drawn
// — the correct, and only reliably testable, place to size and fill every
// panel for both a live terminal and a tcell.SimulationScreen in a test.
//
// It reads that size off d.pages, not d.root: d.pages is the actual
// Application root now (see wire), and tview.Pages only assigns a child
// page's own Rect during its own Draw() — which runs after this before-draw
// callback, not before it (see pages.go's Draw: "if page.Resize { ...
// page.Item.SetRect(...) }"). d.pages' own Rect, by contrast, is set
// synchronously by Application.draw() itself before this callback ever runs
// (root.SetRect(0, 0, width, height), root here being a.root == d.pages) —
// the same guarantee d.root.GetRect() used to provide directly, before
// Pages sat between it and the Application. Reading d.root's own Rect here
// instead would be one frame stale (or zero, on the very first frame ever
// drawn), corrupting every width this function computes.
func (d *dashboard) redraw(tcell.Screen) bool {
	_, _, totalW, totalH := d.pages.GetRect()
	if totalW <= 0 || totalH <= 0 {
		return false
	}

	logHeight := 0
	if d.logVisible {
		logHeight = logPanelHeight
		d.refreshLog(totalW)
	}
	d.root.ResizeItem(d.logView, logHeight, 0)

	if d.helpOpen {
		d.refreshHelp(totalW, totalH)
	}

	if d.palette != nil {
		d.refreshPalette(totalW, totalH)
	}

	if d.confirm != nil {
		d.refreshConfirm(totalW, totalH)
	}

	panelsHeight := totalH - 1 - logHeight // the status bar's own fixed row, and the log panel's when open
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
	d.statusView.SetText(d.footerText(totalW))

	return false
}

// footerText is the bottom row: the prompt's own composing line while "/"
// or Ctrl+S is open (see prompt.Line), the focused panel's confirmed search
// status while one is active (Search.Status — the same "matches for ... (X
// of N)" line search_test.go covers), the most recent cmux failure while one
// is unresolved (d.flash — see runCmuxLogged: this task's own brief puts a
// cmux error here, never in a modal), or the ordinary keybinding hints
// otherwise. Exactly one of these applies at a time, checked in that order.
//
// Whichever of those applies, d.feed's own Source() — "local" or "server" —
// is overlaid onto the right end, in whatever trailing padding is left (see
// withRightTag): without it there is no way to tell "nothing changed" apart
// from "nothing is watching" when the board sits still, which is exactly
// the question this task's own manual verification exists to answer.
// d.feed is nil for every dashboard built directly via newDashboard, as
// every test in this package does unless it sets d.feed itself — the same
// nil-guard convention d.annots/d.undo already establish — and the tag is
// simply omitted in that case.
func (d *dashboard) footerText(w int) string {
	line := d.footerLine(w)
	if d.feed == nil {
		return line
	}
	return withRightTag(line, d.feed.Source(), w)
}

func (d *dashboard) footerLine(w int) string {
	if d.prompt != nil {
		return render.Pad(" "+d.prompt.Line(), w)
	}
	if st, ok := d.layout.Focused().(searchTarget); ok && st.SearchConfirmed() {
		return render.Pad(" "+st.SearchStatusText(), w)
	}
	if d.flash != "" {
		return render.Pad(" "+d.flash, w)
	}
	return StatusBar(focusedBindings(d.layout.Focused()), d.globalBarKeys(), w)
}

// globalBarKeys is the "global" argument footerText hands StatusBar: quit
// (GlobalKeys) followed by chromeKeys()'s own displayable entries — "/",
// "Ctrl+S", and "?" survive StatusBar's internal Displayed() filter ("@"
// and every panel-cycling/screen-mode key do not, same as before).
//
// StatusBar's own doc comment already promises the position this exists to
// fill: "the final global binding (conventionally ?) ... is the one field
// StatusBar guarantees at any width." That promise was previously made to
// an empty seat — GlobalKeys alone is just quit, and chromeKeys() was never
// fed into footerText at all, so "?" (and "/" and "Ctrl+S") were reachable
// only by already knowing they existed. GlobalKeys is placed first and
// chromeKeys() second specifically so its result ends ["quit", "/",
// "Ctrl+S", "?"] — "?" last, because chromeKeys() itself declares "?"
// immediately before "@" (the one DisplayOnScreen: false chrome key), and
// Displayed() preserves declaration order. That makes "?" the protected
// tail StatusBar never drops, and "quit" — reachable at least as safely via
// Ctrl+C — the first thing to go if the bar runs out of room.
func (d *dashboard) globalBarKeys() BindingSet {
	chrome := d.chromeKeys()
	out := make(BindingSet, 0, len(GlobalKeys)+len(chrome))
	out = append(out, GlobalKeys...)
	out = append(out, chrome...)
	return out
}

func (d *dashboard) addSidePanel(ctx Context, width, height int) {
	v := d.views[ctx.Key()]
	d.setPanelContent(v, ctx, width, height)
	d.sideFlex.AddItem(v, height, 0, false)
}

// setPanelContent renders ctx into v at v's own upcoming outer size, minus
// the one cell of border on every side SetBorder(true) always reserves.
func (d *dashboard) setPanelContent(v *tview.TextView, ctx Context, outerW, outerH int) {
	innerW, innerH := outerW-2, outerH-2
	if innerW < 0 {
		innerW = 0
	}
	if innerH < 0 {
		innerH = 0
	}
	// Render before Title: every list panel's Title() reads l.count/l.cursor
	// (panel_list.go), and those are only set by Render's own call to
	// clamp(). Calling SetTitle first drew the *previous* frame's count —
	// invisible as long as a panel's row count never changed between
	// frames, which was every panel until Task 15's Ctrl+S filter: with it,
	// a frame whose Render() actually narrows the row set showed the old,
	// larger "X of N" in the border for exactly that one frame; caught
	// against a real 80-column tmux run, not by any prior unit test, since
	// TestCtrlSFilterActuallyRemovesRows in search_wiring_test.go reads
	// Title() straight off the Projects struct, after Render() has already
	// run via ForceDraw, and so never observed this ordering at all.
	lines := ctx.Render(d.snap, innerW, innerH)
	v.SetTitle(ctx.Title())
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
//
// Uses Layout.Underlying rather than Focused: while a search/filter prompt
// holds modal focus over Attention or Projects, Tasks must keep tracking
// that panel's own selection live rather than freezing the moment "/" or
// Ctrl+S is pressed.
func (d *dashboard) syncTasksProject() {
	focused := d.layout.Underlying()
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
//
// Uses Layout.Underlying rather than Focused for the same reason
// syncTasksProject does: a prompt's own Selected() is always "", and Main
// going blank the instant "/" or Ctrl+S is pressed would make the one panel
// meant to show real detail disappear right when a search wants to prove it
// jumped somewhere real.
func (d *dashboard) resolveMain() {
	selected := d.layout.Underlying().Selected()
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

// paintBorders is the visible sign of both which panel has focus (green)
// and which one has a confirmed search running (cyan, and it takes
// precedence over green — see the task brief: "確定後は... 枠の色をシアンにする").
// Every other frame holds tview's own default border color.
//
// Uses Layout.Underlying rather than Focused so the target panel stays
// green (or turns cyan on confirm) even while a "/" or Ctrl+S prompt holds
// modal focus over it — the prompt itself is never drawn as a bordered
// panel at all (see prompt.go), so there is nothing else for a viewer to
// read as "this is what I'm typing into" besides the target panel's own
// frame.
func (d *dashboard) paintBorders() {
	focused := d.layout.Underlying()
	for _, ctx := range d.layout.Sides() {
		if st, ok := ctx.(searchTarget); ok && st.SearchConfirmed() {
			colorFrameSearching(d.views[ctx.Key()])
			continue
		}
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

// colorFrameSearching is the cyan frame a panel gets once its own search is
// confirmed (Enter pressed) — tcell.ColorAqua is cyan (0x00FFFF); tcell has
// no separate ColorCyan constant.
func colorFrameSearching(v *tview.TextView) {
	v.SetBorderColor(tcell.ColorAqua)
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
