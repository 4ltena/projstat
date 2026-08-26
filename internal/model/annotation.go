package model

// Annotation is what the operator added on top of what was derived: priority,
// a snooze, a note, a pin.
//
// It lives in model rather than in the UI packages because the storage layer
// reads and writes it, and the web dashboard should be able to show the same
// values without depending on the terminal UI.
type Annotation struct {
	Priority    int    `json:"priority,omitempty"`    // 0 unset .. 3 highest
	SnoozeUntil int64  `json:"snoozeUntil,omitempty"` // unix seconds
	Note        string `json:"note,omitempty"`
	Pinned      bool   `json:"pinned,omitempty"`
}

// Snoozed reports whether this annotation currently hides its row.
func (a Annotation) Snoozed(now int64) bool { return a.SnoozeUntil > now }
