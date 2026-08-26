package tui

import "testing"

// TestPromptInsertRuneBuildsTheBuffer covers the mechanism
// TestQTypesIntoTheFilterPromptInsteadOfQuitting (search_wiring_test.go)
// relies on end to end: InsertRune must append exactly the given rune, in
// order, for any character at all — q included, since it is also a
// GlobalKeys spelling and would quit the board if it ever reached that
// path instead.
func TestPromptInsertRuneBuildsTheBuffer(t *testing.T) {
	p := newPrompt("/", nil, nil, nil)
	for _, r := range "qz1" {
		p.InsertRune(r)
	}
	if got := string(p.buffer); got != "qz1" {
		t.Errorf("buffer = %q, want %q", got, "qz1")
	}
	if got := p.Line(); got != "/qz1" {
		t.Errorf("Line() = %q, want %q", got, "/qz1")
	}
}

// TestPromptInsertRuneAcceptsJapanese covers why InsertRune exists at all
// instead of a declared per-rune Bindings() entry: this board renders
// Japanese from real project documents (see render/width.go's own doc
// comment), and a search or filter term typed against one of those paths
// must accept the same text, not just ASCII.
func TestPromptInsertRuneAcceptsJapanese(t *testing.T) {
	p := newPrompt("/", nil, nil, nil)
	for _, r := range "日本語" {
		p.InsertRune(r)
	}
	if got := string(p.buffer); got != "日本語" {
		t.Errorf("buffer = %q, want %q", got, "日本語")
	}
}

func TestPromptBackspaceRemovesOneRune(t *testing.T) {
	p := newPrompt("", nil, nil, nil)
	p.InsertRune('a')
	p.InsertRune('b')
	p.backspace()
	if got := string(p.buffer); got != "a" {
		t.Errorf("buffer after one backspace = %q, want %q", got, "a")
	}
	p.backspace()
	p.backspace() // one past empty must not panic or go negative
	if got := string(p.buffer); got != "" {
		t.Errorf("buffer = %q, want empty", got)
	}
}

func TestPromptOnChangeFiresOnEveryEdit(t *testing.T) {
	var seen []string
	p := newPrompt("", func(term string) { seen = append(seen, term) }, nil, nil)
	p.InsertRune('a')
	p.InsertRune('b')
	p.backspace()
	want := []string{"a", "ab", "a"}
	if len(seen) != len(want) {
		t.Fatalf("onChange calls = %v, want %v", seen, want)
	}
	for i := range want {
		if seen[i] != want[i] {
			t.Errorf("onChange call %d = %q, want %q", i, seen[i], want[i])
		}
	}
}

// TestPromptOnChangeIsOptional covers Ctrl+S's own prompt (see
// dashboard.startFilter): passing nil for onChange must not panic on every
// keystroke, since the filter prompt deliberately has no live preview.
func TestPromptOnChangeIsOptional(t *testing.T) {
	p := newPrompt("filter: ", nil, nil, nil)
	p.InsertRune('x')
	p.backspace()
}

func TestPromptConfirmAndCancelFireOnce(t *testing.T) {
	var confirmed, canceled int
	var confirmedTerm string
	p := newPrompt("", nil, func(term string) {
		confirmed++
		confirmedTerm = term
	}, func() { canceled++ })

	p.InsertRune('h')
	p.InsertRune('i')
	p.confirm()
	if confirmed != 1 || confirmedTerm != "hi" {
		t.Errorf("confirmed=%d confirmedTerm=%q, want 1 and %q", confirmed, confirmedTerm, "hi")
	}
	p.cancel()
	if canceled != 1 {
		t.Errorf("canceled=%d, want 1", canceled)
	}
}

// TestPromptBindingsOnlyDeclaresTheThreeNamedKeys guards the design this
// task's own ADD-ON motivates: Bindings() must not try to enumerate
// printable runes one by one (an earlier version of this file did, and
// could never have covered Japanese input) — only the three named keys
// composing needs. Everything else reaches the buffer through handleKey's
// textInput catch-all (app.go), proven end to end by
// TestQTypesIntoTheFilterPromptInsteadOfQuitting and
// TestFooterStaysExactlyTheGivenWidthWithJapaneseInput
// (search_wiring_test.go).
func TestPromptBindingsOnlyDeclaresTheThreeNamedKeys(t *testing.T) {
	p := newPrompt("", nil, nil, nil)
	bs := p.Bindings()
	got := map[string]bool{}
	for _, b := range bs {
		for _, k := range b.Keys {
			got[k] = true
		}
	}
	want := []string{"Backspace", "Enter", "Esc"}
	if len(got) != len(want) {
		t.Fatalf("Bindings() declares %v, want exactly %v", got, want)
	}
	for _, k := range want {
		if !got[k] {
			t.Errorf("Bindings() is missing %q", k)
		}
		if b, ok := got["q"]; ok && b {
			t.Error(`Bindings() declares "q" directly — it must reach InsertRune through handleKey's catch-all instead`)
		}
	}
}

// TestPromptImplementsTextInput guards the interface handleKey's catch-all
// (app.go) type-asserts against — a compile-time check disguised as a
// runtime one, since a missing method here would be a build failure in
// app.go instead, but this documents the contract next to the type it
// covers.
func TestPromptImplementsTextInput(t *testing.T) {
	var _ textInput = newPrompt("", nil, nil, nil)
}
