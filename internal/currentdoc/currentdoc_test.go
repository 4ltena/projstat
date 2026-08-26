package currentdoc

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseExtractsNextAction(t *testing.T) {
	in := "" +
		"# 現在の状態\n\n" +
		"- 更新: 2026-07-20 14:16 JST\n" +
		"- 対象: M3.1 ターミナルタブ削除\n\n" +
		"## 完了した作業\n\n" +
		"- 右クリックメニューから削除できる。\n\n" +
		"## 次の作業\n\n" +
		"二段階確認と削除結果の実機確認のみ利用者側に残る。\n" +
		"あわせて Windows 版の確認も要る。\n\n" +
		"## 検証\n\n" +
		"- `go test ./...`: 成功\n"

	got := Parse(in)

	if len(got.NextAction) != 2 {
		t.Fatalf("NextAction = %+v, want 2 lines", got.NextAction)
	}
	if got.NextAction[0] != "二段階確認と削除結果の実機確認のみ利用者側に残る。" {
		t.Errorf("NextAction[0] = %q", got.NextAction[0])
	}
	if !got.HasVerification {
		t.Error("want HasVerification")
	}
	if got.UpdatedUnix == 0 {
		t.Error("want UpdatedUnix parsed from the 更新 line")
	}
}

func TestParseCapsNextActionAtThreeLines(t *testing.T) {
	in := "## 次の作業\n\na\nb\nc\nd\ne\n"
	if got := Parse(in); len(got.NextAction) != 3 {
		t.Errorf("got %d lines, want the cap of 3: %+v", len(got.NextAction), got.NextAction)
	}
}

func TestParseFallsBackToTheFirstThreeLines(t *testing.T) {
	in := "# HANDOFF\n\nまだ何も決まっていない。\n次に読むのは README。\n"
	got := Parse(in)
	if len(got.NextAction) == 0 {
		t.Fatal("want a fallback when there is no 次の作業 heading")
	}
	if got.NextAction[0] != "まだ何も決まっていない。" {
		t.Errorf("NextAction[0] = %q, want the first non-heading line", got.NextAction[0])
	}
}

func TestParseStopsAtTheNextHeading(t *testing.T) {
	in := "## 次の作業\n\nやること。\n\n## 制約と補足\n\n別の話。\n"
	got := Parse(in)
	if len(got.NextAction) != 1 || got.NextAction[0] != "やること。" {
		t.Errorf("NextAction = %+v, want only the line before the next heading", got.NextAction)
	}
}

func TestParseTreatsNoneAsEmpty(t *testing.T) {
	in := "## 次の作業\n\nなし。\n"
	if got := Parse(in); len(got.NextAction) != 0 {
		t.Errorf("NextAction = %+v, want empty when the doc says なし", got.NextAction)
	}
}

// TestNextHeadingRegex is a regression test for a defect in the original
// heading regex: it end-anchored right after the keyword, so it never matched
// "## 次にやること（再開時TODO）" — the most common real-world form of this
// heading in the corpus under /Users/kn/File/projects, appearing roughly two
// and a half times as often as the bare "## 次にやること" form. Each case
// here is a heading actually seen in that corpus (or, for the negatives, a
// heading that looks similar but is not a "what's next" section).
func TestNextHeadingRegex(t *testing.T) {
	cases := []struct {
		name string
		line string
		want bool
	}{
		{"bare 次の作業", "## 次の作業", true},
		{"bare 次にやること", "## 次にやること", true},
		{"次にやること with trailing parenthetical", "## 次にやること（再開時TODO）", true},
		{"次の一手", "## 次の一手", true},
		{"English Next Steps", "## Next Steps", true},
		{"English next, lowercase", "## next", true},
		{"次回読むファイル names files to read, not work to do", "## 次回読むファイル", false},
		{"Next.js の設定 merely starts with the keyword", "## Next.js の設定", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := nextHeadingRe.MatchString(c.line); got != c.want {
				t.Errorf("nextHeadingRe.MatchString(%q) = %v, want %v", c.line, got, c.want)
			}
		})
	}
}

// TestParseHandlesTrailingParenthetical exercises the fix end-to-end (not
// just the regex in isolation): the most common heading form in the real
// corpus must still yield a populated NextAction.
func TestParseHandlesTrailingParenthetical(t *testing.T) {
	in := "## 次にやること（再開時TODO）\n\nA を片付ける。\nB も確認する。\n"
	got := Parse(in)
	if len(got.NextAction) != 2 || got.NextAction[0] != "A を片付ける。" {
		t.Errorf("NextAction = %+v, want 2 lines from the parenthetical-heading section", got.NextAction)
	}
}

func TestReadPrefersCurrentOverHandoff(t *testing.T) {
	dir := t.TempDir()
	mkdirAll(t, filepath.Join(dir, "docs/superpowers"))
	mkdirAll(t, filepath.Join(dir, "docs"))
	writeFile(t, filepath.Join(dir, "docs/superpowers/CURRENT.md"), "## 次の作業\n\ncurrent の中身。\n")
	writeFile(t, filepath.Join(dir, "docs/HANDOFF.md"), "## 次の作業\n\nhandoff の中身。\n")

	got := Read(dir)
	if got.Source != "docs/superpowers/CURRENT.md" {
		t.Errorf("Source = %q, want CURRENT.md", got.Source)
	}
	if len(got.NextAction) == 0 || got.NextAction[0] != "current の中身。" {
		t.Errorf("NextAction = %+v", got.NextAction)
	}
}

func TestReadFallsBackToMtimeWhenNoUpdatedLine(t *testing.T) {
	dir := t.TempDir()
	mkdirAll(t, filepath.Join(dir, "docs"))
	writeFile(t, filepath.Join(dir, "docs/HANDOFF.md"), "## 次の作業\n\nやること。\n")

	got := Read(dir)
	if got.UpdatedUnix == 0 {
		t.Error("want UpdatedUnix from the file mtime when the body has no 更新 line")
	}
}

func TestReadOnMissingProjectIsZero(t *testing.T) {
	got := Read(filepath.Join(t.TempDir(), "does-not-exist"))
	if got.Source != "" || len(got.NextAction) != 0 {
		t.Errorf("got %+v, want the zero Doc", got)
	}
}

func mkdirAll(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}
