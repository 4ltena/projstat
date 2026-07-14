package transcript

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHeadSkipsOverlongLinesAndKeepsGoing(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.jsonl")
	huge := strings.Repeat("x", 200*1024) // 200 KiB: bufio.Scanner の既定 64 KiB を超える
	body := "first\n" + huge + "\nthird\n"
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	lines, mod, err := head(p, 8)
	if err != nil {
		t.Fatalf("head: %v", err)
	}
	if mod.IsZero() {
		t.Error("mod time is zero")
	}
	got := make([]string, len(lines))
	for i, l := range lines {
		got[i] = string(l)
	}
	want := []string{"first", "third"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("head = %v, want %v (the overlong line must be skipped, not fatal)", got, want)
	}
}

func TestHeadStopsAtMaxLines(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "b.jsonl")
	if err := os.WriteFile(p, []byte("1\n2\n3\n4\n5\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	lines, _, err := head(p, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 3 {
		t.Errorf("len(lines) = %d, want 3", len(lines))
	}
}
