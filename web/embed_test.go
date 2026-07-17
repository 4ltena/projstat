package web

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"testing"
)

func TestStaticDoesNotExposeConfidenceControls(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"index.html", "app.js", "style.css"} {
		name := name
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			contents, err := fs.ReadFile(Static, name)
			if err != nil {
				t.Fatalf("read embedded asset: %v", err)
			}
			for _, legacy := range [][]byte{[]byte("confidence"), []byte("lowconf"), []byte("確信度")} {
				if bytes.Contains(contents, legacy) {
					t.Errorf("%s still contains %q", name, legacy)
				}
			}
		})
	}
}

func TestStaticIncludesPinnedTerminalAssets(t *testing.T) {
	t.Parallel()

	want := map[string]string{
		"vendor/xterm/xterm.js":     "1f991ac3b4b283ebf96e60ae23a00a52765dd3a2e46fa6fdda9f1aab032f7495",
		"vendor/xterm/addon-fit.js": "bdaefa370b1bfc42ee88d46fe6072400902a4d4b2d45cd93438dda9b23c97089",
	}
	for name, wantSHA := range want {
		name, wantSHA := name, wantSHA
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			contents, err := fs.ReadFile(Static, name)
			if err != nil {
				t.Fatalf("read embedded asset: %v", err)
			}
			gotSHA := fmt.Sprintf("%x", sha256.Sum256(contents))
			if gotSHA != wantSHA {
				t.Fatalf("sha256 = %s, want %s", gotSHA, wantSHA)
			}
		})
	}

	for _, name := range []string{"vendor/xterm/xterm.css", "vendor/xterm/LICENSE"} {
		name := name
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			contents, err := fs.ReadFile(Static, name)
			if err != nil {
				t.Fatalf("read embedded asset: %v", err)
			}
			if len(contents) == 0 {
				t.Fatal("embedded asset is empty")
			}
		})
	}
}
