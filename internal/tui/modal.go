package tui

import "github.com/4ltena/projstat/internal/tui/state"

// unconfirmed lists the actions that do not ask first.
//
// The list is of what is safe, not of what is dangerous, so a new action
// added later asks by default. Getting that default backwards is how a
// board starts launching processes nobody asked for.
var unconfirmed = map[string]bool{
	"open in cmux":  true, // moves focus, starts nothing
	"snooze":        true, // reversible with z
	"priority":      true,
	"priority up":   true,
	"priority down": true,
	"pin":           true,
	"memo":          true,
}

// NeedsConfirmation reports whether an action must show a modal first.
func NeedsConfirmation(action string) bool { return !unconfirmed[action] }

// confirmModal is the small centered "are you sure" overlay Confirm (app.go)
// opens: the action name as its title, one question line as its body, enter
// confirms, esc cancels. No typed confirmation word — the task this guards
// is starting a process with a stray keypress, not an irreversible delete,
// so a single deliberate keypress is the bar this package sets (see this
// task's own brief).
//
// It follows the same shape every other overlay in this package already
// does — prompt (prompt.go), helpScreen (help.go), palette (palette.go): a
// Context implementing KindPopup, driven entirely through Bindings() and
// handleKey's own "the focused context claims first" routing (app.go), not
// a raw tview.Modal taking its own native focus outside that routing. A raw
// tview.Modal would be invisible to reachability_test.go's own walk of every
// declared key (it declares none) and its own internal Enter/Esc handling
// would race Layout's separate idea of what has focus — the exact class of
// gap this package's own architecture exists to close everywhere else.
//
// confirmModal is covered by that walk through declaredKeyOwners' own
// direct collect("confirmModal.Bindings()", ...) call — the same way the
// search/filter prompt is (see reachability_test.go's own comment on why
// prompt is collected directly rather than through allBindingScopes), not
// through allBindingScopes()/the command palette's own walk: Enter/Esc
// confirming or canceling an overlay are not meaningful palette entries,
// the same reasoning allBindingScopes' own doc comment already gives for
// excluding the prompt.
type confirmModal struct {
	title    string
	question string
	onYes    func() error
	onDone   func() // called once the modal is dismissed, confirmed or cancelled
}

func (c *confirmModal) Key() string                              { return "confirm" }
func (c *confirmModal) Title() string                            { return c.title }
func (c *confirmModal) Kind() Kind                               { return KindPopup }
func (c *confirmModal) Selected() string                         { return "" }
func (c *confirmModal) Render(state.Snapshot, int, int) []string { return nil }

// Line is the one-line question the centered box shows under the title.
func (c *confirmModal) Line() string { return c.question }

// Bindings covers only enter and esc — composing no text, this overlay has
// nothing else to claim.
func (c *confirmModal) Bindings() BindingSet {
	return BindingSet{
		{Keys: []string{"Enter"}, Description: "confirm", Handler: func() error { c.confirm(); return nil }},
		{Keys: []string{"Esc"}, Description: "cancel", Handler: func() error { c.cancel(); return nil }},
	}
}

func (c *confirmModal) confirm() {
	if c.onDone != nil {
		defer c.onDone()
	}
	if c.onYes != nil {
		_ = c.onYes()
	}
}

func (c *confirmModal) cancel() {
	if c.onDone != nil {
		c.onDone()
	}
}
