package handoff

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadPrefersDocsHandoff(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "docs"), 0o700)
	os.WriteFile(filepath.Join(dir, "docs", "HANDOFF.md"), []byte("# docs のほう\n本文\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "HANDOFF.md"), []byte("# ルートのほう\n"), 0o600)

	text, path, ok := Read(dir)
	if !ok {
		t.Fatal("!ok")
	}
	if path != "docs/HANDOFF.md" {
		t.Errorf("path = %q, want docs/HANDOFF.md", path)
	}
	if !strings.Contains(text, "docs のほう") {
		t.Errorf("text = %q", text)
	}
}

func TestReadFallsBackToRoot(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "HANDOFF.md"), []byte("ルート\n"), 0o600)
	_, path, ok := Read(dir)
	if !ok || path != "HANDOFF.md" {
		t.Errorf("path = %q, ok = %v", path, ok)
	}
}

func TestReadMissingIsNotAnError(t *testing.T) {
	// HANDOFF の運用はまだ始まっていない。無いのが正常であって、異常ではない。
	if _, _, ok := Read(t.TempDir()); ok {
		t.Error("ok = true for a project with no HANDOFF")
	}
}

func TestReadTruncates(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "HANDOFF.md"), []byte(strings.Repeat("あ", 5000)), 0o600)
	text, _, _ := Read(dir)
	if len(text) > MaxBytes+8 { // 末尾の文字境界の調整ぶん
		t.Errorf("len = %d, want <= %d", len(text), MaxBytes)
	}
	if !strings.HasSuffix(text, "…") {
		t.Error("a truncated excerpt must say so")
	}
}
