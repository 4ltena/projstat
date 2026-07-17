package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestRunClassifyJSON(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "alpha")
	if err := os.MkdirAll(filepath.Join(project, "docs", "superpowers", "specs"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "docs", "superpowers", "specs", "2026-01-01-x-design.md"), []byte("# x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "projects.toml"), []byte("[settings]\nport=7777\n\n[[project]]\npath=\"alpha\"\nname=\"alpha\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if code := runClassify([]string{"-json", "-root", root}, &stdout, &stderr); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, stderr.String())
	}

	var rows []map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &rows); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, stdout.String())
	}
	if len(rows) != 1 || rows[0]["path"] != "alpha" {
		t.Fatalf("rows = %+v", rows)
	}
	if rows[0]["stage"] != "planning" {
		t.Errorf("stage = %q, want planning", rows[0]["stage"])
	}
	if _, ok := rows[0]["confidence"]; ok {
		t.Errorf("removed confidence field is present: %+v", rows[0])
	}
	signals, ok := rows[0]["signals"].(map[string]any)
	if !ok {
		t.Fatalf("signals = %#v, want object", rows[0]["signals"])
	}
	if _, ok := signals["hasClaudeMd"]; ok {
		t.Errorf("removed hasClaudeMd field is present: %+v", signals)
	}
}

func TestRunClassifyTextIncludesEvidence(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "alpha"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "projects.toml"), []byte("[[project]]\npath=\"alpha\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if code := runClassify([]string{"-root", root}, &stdout, &stderr); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, stderr.String())
	}
	for _, want := range []string{"alpha", "planning", "spec=0", "progress=false"} {
		if !bytes.Contains(stdout.Bytes(), []byte(want)) {
			t.Errorf("output does not contain %q:\n%s", want, stdout.String())
		}
	}
	if bytes.Contains(stdout.Bytes(), []byte(" low ")) || bytes.Contains(stdout.Bytes(), []byte(" medium ")) || bytes.Contains(stdout.Bytes(), []byte(" high ")) {
		t.Errorf("text output still contains a confidence column:\n%s", stdout.String())
	}
}
