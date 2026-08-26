package render

import "testing"

func TestWidthCountsFullWidthRunesAsTwo(t *testing.T) {
	cases := map[string]int{
		"abc":     3,
		"実機確認": 8,
		"a実b":    4,
		"":        0,
	}
	for in, want := range cases {
		if got := Width(in); got != want {
			t.Errorf("Width(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestPadFillsToTheRequestedColumns(t *testing.T) {
	if got := Pad("実機", 8); Width(got) != 8 {
		t.Errorf("Pad(%q, 8) has width %d, want 8", got, Width(got))
	}
}

func TestPadTruncatesRatherThanOverflow(t *testing.T) {
	got := Pad("実機確認をする", 6)
	if Width(got) != 6 {
		t.Errorf("width = %d, want exactly 6: %q", Width(got), got)
	}
}

func TestPadNeverSplitsAFullWidthRune(t *testing.T) {
	// Cutting at an odd column inside a 2-wide rune must drop the rune, not
	// emit half of it: a split rune corrupts every column to its right.
	got := Pad("実機", 3)
	if Width(got) > 3 {
		t.Errorf("width = %d, want <= 3: %q", Width(got), got)
	}
	for _, r := range got {
		if r == '実' || r == '機' {
			continue
		}
		if r != ' ' && r != '…' {
			t.Errorf("unexpected rune %q in %q", r, got)
		}
	}
}

func TestTruncatePathKeepsTheTail(t *testing.T) {
	in := "school/internships/jigjig/sabera-presentation-copilot"
	got := TruncatePath(in, 30)
	if Width(got) > 30 {
		t.Errorf("width = %d, want <= 30: %q", Width(got), got)
	}
	if !hasSuffix(got, "sabera-presentation-copilot") {
		t.Errorf("got %q, want the leaf preserved", got)
	}
}

func TestTruncatePathReturnsShortPathsUnchanged(t *testing.T) {
	if got := TruncatePath("tools/projstat", 30); got != "tools/projstat" {
		t.Errorf("got %q, want unchanged", got)
	}
}

func hasSuffix(s, suffix string) bool {
	return len(s) >= len(suffix) && s[len(s)-len(suffix):] == suffix
}
