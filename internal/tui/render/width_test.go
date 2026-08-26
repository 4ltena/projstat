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

// TestTruncatePathHandlesTheLeafWidthBoundary covers the width right at and
// around the leaf's own width, where a fencepost bug hides: a guard of
// "leaf width + 1 >= max" fires even when the leaf already fits, corrupting
// its trailing character with an unnecessary ellipsis. Middle-of-the-range
// widths (as in TestTruncatePathKeepsTheTail, max=30) never exercise this;
// only the boundary does.
func TestTruncatePathHandlesTheLeafWidthBoundary(t *testing.T) {
	// A real corpus path: the leaf alone is 27 columns wide (all ASCII).
	const in = "school/internships/jigjig/sabera-presentation-copilot"
	const leaf = "sabera-presentation-copilot"
	if w := Width(leaf); w != 27 {
		t.Fatalf("test setup: Width(leaf) = %d, want 27", w)
	}

	t.Run("leaf one column short of fitting", func(t *testing.T) {
		got := TruncatePath(in, 26)
		if Width(got) > 26 {
			t.Errorf("width = %d, want <= 26: %q", Width(got), got)
		}
		if got == leaf {
			t.Errorf("got %q, want the leaf actually truncated — it does not fit in 26", got)
		}
	})

	t.Run("leaf fits exactly", func(t *testing.T) {
		if got := TruncatePath(in, 27); got != leaf {
			t.Errorf("got %q, want the bare leaf %q unchanged — it fits exactly, nothing should be dropped", got, leaf)
		}
	})

	t.Run("leaf fits with a column to spare", func(t *testing.T) {
		if got := TruncatePath(in, 28); got != leaf {
			t.Errorf("got %q, want the bare leaf %q — a spare column must not force a spurious ellipsis", got, leaf)
		}
	})
}

func hasSuffix(s, suffix string) bool {
	return len(s) >= len(suffix) && s[len(s)-len(suffix):] == suffix
}
