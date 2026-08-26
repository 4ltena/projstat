package model

// Task is one row of a .superpowers/sdd/progress.md ledger.
//
// Title is empty when the ledger writes only a state ("Task 3: complete").
// That form carries no title to recover, and inventing one would put text on
// the board that is not in the file.
type Task struct {
	Number int    `json:"number"`
	Title  string `json:"title,omitempty"`
	State  string `json:"state"` // complete / in-progress / pending
}
