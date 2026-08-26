package tui

import (
	"github.com/4ltena/projstat/internal/tui/state"
)

// prompt is the modal, text-owning Context "/" and Ctrl+S open: while it
// holds Layout's modal focus, handleKey's own "the focused context claims
// first" routing (see app.go's handleKey doc comment) hands every
// keystroke to prompt before GlobalKeys or chromeKeys ever see it — three
// named keys through prompt.Bindings() (Backspace, Enter, Esc), everything
// else straight to InsertRune through handleKey's textInput catch-all. That
// is what lets typing the letter q insert a "q" into the buffer instead of
// quitting the whole board, the exact gap this task exists to finally
// exercise — and, just as deliberately, what lets it accept a Japanese
// search term too, since InsertRune never goes through declared-spelling
// matching at all.
//
// It is not drawn as a bordered panel like the four side panels: its
// content is the footer line while composing (see Line, and app.go's
// footerText), which is why Render is a stub — nothing calls it.
type prompt struct {
	label  string // shown before the typed text, e.g. "/" or "filter: "
	buffer []rune

	onChange  func(term string) // called after every edit, live
	onConfirm func(term string) // called once, on Enter
	onCancel  func()            // called once, on Esc
}

// newPrompt builds a prompt. onChange may be nil (Ctrl+S's filter prompt
// does not live-update — see search.go's own doc comment: the confirmed
// term is what lands in a panel's filter field, not every keystroke).
func newPrompt(label string, onChange, onConfirm func(string), onCancel func()) *prompt {
	return &prompt{label: label, onChange: onChange, onConfirm: onConfirm, onCancel: onCancel}
}

func (p *prompt) Key() string                              { return "prompt" }
func (p *prompt) Title() string                            { return p.label }
func (p *prompt) Kind() Kind                               { return KindPopup }
func (p *prompt) Selected() string                         { return "" }
func (p *prompt) Render(state.Snapshot, int, int) []string { return nil }

// Line is the footer text while composing: the label plus whatever has been
// typed so far, e.g. "/tools" or "filter: tools".
func (p *prompt) Line() string { return p.label + string(p.buffer) }

// Bindings covers only the three named keys composing needs: Backspace,
// Enter, and Esc. It deliberately does NOT enumerate printable runes one by
// one the way an earlier version of this file did — no static Keys list
// could ever cover every Unicode code point a real project path or
// category might contain (this board renders Japanese from real project
// documents), so ordinary typed characters reach InsertRune through
// handleKey's own textInput catch-all (app.go) instead, straight off the
// event's rune, never through declared-spelling matching at all.
func (p *prompt) Bindings() BindingSet {
	return BindingSet{
		{Keys: []string{"Backspace"}, Handler: func() error { p.backspace(); return nil }},
		{Keys: []string{"Enter"}, Handler: func() error { p.confirm(); return nil }},
		{Keys: []string{"Esc"}, Handler: func() error { p.cancel(); return nil }},
	}
}

// InsertRune appends r to the buffer. It is called two ways: directly by
// handleKey's textInput catch-all for an ordinary typed character
// (app.go), and, in tests, on its own — either way the effect is the same.
func (p *prompt) InsertRune(r rune) {
	p.buffer = append(p.buffer, r)
	if p.onChange != nil {
		p.onChange(string(p.buffer))
	}
}

func (p *prompt) backspace() {
	if len(p.buffer) == 0 {
		return
	}
	p.buffer = p.buffer[:len(p.buffer)-1]
	if p.onChange != nil {
		p.onChange(string(p.buffer))
	}
}

func (p *prompt) confirm() {
	if p.onConfirm != nil {
		p.onConfirm(string(p.buffer))
	}
}

func (p *prompt) cancel() {
	if p.onCancel != nil {
		p.onCancel()
	}
}
