// Package tui renders the project board in a terminal, in the pane where
// other cmux workspaces keep lazygit.
//
// It owns no processes. Starting an agent or a shell is cmux's job; this
// package only decides what to look at.
package tui

import (
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// Options is what the subcommand hands the UI.
type Options struct {
	Root   string
	NoCmux bool
}

// Run starts the UI and returns when the user quits.
func Run(opts Options) error {
	app := tview.NewApplication()
	placeholder := tview.NewTextView().
		SetText("projstat — press q to quit").
		SetTextAlign(tview.AlignCenter)
	placeholder.SetBorder(true)

	app.SetInputCapture(func(ev *tcell.EventKey) *tcell.EventKey {
		if ev.Rune() == 'q' {
			app.Stop()
			return nil
		}
		return ev
	})

	return app.SetRoot(placeholder, true).Run()
}
