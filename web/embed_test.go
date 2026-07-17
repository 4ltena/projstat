package web

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"regexp"
	"testing"
)

func TestStaticDoesNotExposeConfidenceControls(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"index.html", "app.js", "batch.js", "style.css"} {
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

func TestStaticIncludesBatchTerminalControls(t *testing.T) {
	t.Parallel()

	index, err := fs.ReadFile(Static, "index.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, marker := range [][]byte{
		[]byte(`id="batch-toolbar"`),
		[]byte(`id="batch-toolbar-status"`),
		[]byte(`id="batch-panel"`),
		[]byte(`id="batch-input"`),
		[]byte(`id="batch-append-enter"`),
		[]byte(`src="batch.js"`),
	} {
		if !bytes.Contains(index, marker) {
			t.Errorf("index.html does not contain %q", marker)
		}
	}
	if bytes.Index(index, []byte(`src="batch.js"`)) > bytes.Index(index, []byte(`src="app.js"`)) {
		t.Fatal("batch.js must load before app.js")
	}

	batch, err := fs.ReadFile(Static, "batch.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, marker := range [][]byte{
		[]byte("buildOpenRequest"),
		[]byte("buildInputRequest"),
		[]byte("summarizeResults"),
	} {
		if !bytes.Contains(batch, marker) {
			t.Errorf("batch.js does not contain %q", marker)
		}
	}
}

func TestAppReferencesExistingElementIDs(t *testing.T) {
	t.Parallel()
	index, err := fs.ReadFile(Static, "index.html")
	if err != nil {
		t.Fatal(err)
	}
	app, err := fs.ReadFile(Static, "app.js")
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`getElementById\("([^"]+)"\)`)
	for _, match := range re.FindAllSubmatch(app, -1) {
		marker := []byte(`id="` + string(match[1]) + `"`)
		if !bytes.Contains(index, marker) {
			t.Errorf("app.js references missing element %q", match[1])
		}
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
