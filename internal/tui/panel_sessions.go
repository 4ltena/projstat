package tui

import (
	"github.com/4ltena/projstat/internal/session"
	"github.com/4ltena/projstat/internal/tui/render"
	"github.com/4ltena/projstat/internal/tui/state"
)

// Sessions is every live session across every project, not just the one
// state.Build picked as each project's "most urgent" session — a project can
// have more than one open session (this user runs Claude and Codex side by
// side), and this is the only panel that shows all of them.
type Sessions struct {
	list
	sessions []session.Session
}

func NewSessions() *Sessions {
	s := &Sessions{}
	s.number, s.name = 3, "Sessions"
	return s
}

func (p *Sessions) Key() string { return "sessions" }

func (p *Sessions) Render(s state.Snapshot, w, h int) []string {
	p.sessions = s.Sessions
	p.clamp(len(p.sessions), h)
	if len(p.sessions) == 0 {
		return emptyLines("no live sessions", w, h)
	}
	rows := p.window(p.sessions, h)
	lines := render.SessionList(rows, s.TakenAt, w)
	return colorizeRows(lines, p.cursor-p.top, func(i int) string {
		return sessionMarkColor(rows[i].Status)
	})
}

// Selected reflects a session's CWD rather than a project path: Sessions
// carries no resolved project path of its own — state.Build deliberately
// leaves cwd-to-project resolution to its caller (see its doc comment) — so
// CWD is the only identifier a session naturally carries. The main panel
// matches this against each row's already-resolved Session.CWD.
func (p *Sessions) Selected() string {
	if p.cursor < 0 || p.cursor >= len(p.sessions) {
		return ""
	}
	return p.sessions[p.cursor].CWD
}

// rowKeys is cursorPanel's own row-identity accessor (app.go's
// capturePositions/restorePositions), keyed by CWD — matching
// Selected() (see its own doc comment for why Sessions has no resolved
// project path of its own to use instead) — so a live tick that reorders
// Sessions by Urgency/LastEventTS moves the cursor with the row it was on
// instead of leaving it at a now-unrelated numeric index.
func (p *Sessions) rowKeys(s state.Snapshot) []string {
	keys := make([]string, len(s.Sessions))
	for i, sess := range s.Sessions {
		keys[i] = sess.CWD
	}
	return keys
}

func (p *Sessions) Bindings() BindingSet {
	return p.searchBindings(BindingSet{
		{Keys: []string{"j", "Down"}, Description: "down"},
		{Keys: []string{"k", "Up"}, Description: "up"},
	})
}

// SearchRows is the text "/" matches against for this panel — CWD, the same
// identifier Selected() itself returns (see Selected's own doc comment for
// why Sessions has no resolved project path of its own to use instead).
func (p *Sessions) SearchRows() []string {
	out := make([]string, len(p.sessions))
	for i, s := range p.sessions {
		out[i] = s.CWD
	}
	return out
}

// window is Sessions' own viewport slice: list.window is specific to
// []state.Row, and a session list is a different element type.
func (p *Sessions) window(sessions []session.Session, height int) []session.Session {
	end := p.top + height
	if end > len(sessions) {
		end = len(sessions)
	}
	if p.top > end {
		return nil
	}
	return sessions[p.top:end]
}
