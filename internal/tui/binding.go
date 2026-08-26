package tui

import "fmt"

// Binding is one key and what it does, declared as data so the bottom bar and
// the ? screen can be generated from the same source the handler comes from.
//
// Declaring the description next to the handler is what keeps the two from
// drifting: a bar built from a separate list goes stale the first time a key
// changes.
type Binding struct {
	Keys        []string
	Handler     func() error
	Description string
	Tooltip     string

	// DisplayOnScreen selects the small subset shown on the bottom bar. The ?
	// screen shows everything regardless.
	DisplayOnScreen bool
}

// BindingSet is one scope's bindings, in the order they should be shown.
type BindingSet []Binding

// Displayed is the subset the bottom bar draws, in declaration order.
func (s BindingSet) Displayed() []Binding {
	out := make([]Binding, 0, len(s))
	for _, b := range s {
		if b.DisplayOnScreen {
			out = append(out, b)
		}
	}
	return out
}

// Validate reports a key bound twice in one scope. Silently shadowing a key is
// the failure mode that is hardest to notice at runtime.
func (s BindingSet) Validate() error {
	seen := map[string]string{}
	for _, b := range s {
		for _, k := range b.Keys {
			if prev, ok := seen[k]; ok {
				return fmt.Errorf("key %q is bound to both %q and %q", k, prev, b.Description)
			}
			seen[k] = b.Description
		}
	}
	return nil
}

// MatchKey reports whether name is one of b's keys.
func MatchKey(b Binding, name string) bool {
	for _, k := range b.Keys {
		if k == name {
			return true
		}
	}
	return false
}
