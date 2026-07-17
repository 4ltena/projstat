package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestRunAuditJSONIsReadOnly(t *testing.T) {
	root := t.TempDir()
	writeAuditFile(t, filepath.Join(root, "alpha", "CLAUDE.md"), "# alpha")
	writeAuditFile(t, filepath.Join(root, "beta", "AGENTS.md"), "# beta")
	writeAuditFile(t, filepath.Join(root, "gamma", "README.md"), "# gamma")

	tomlPath := filepath.Join(root, "projects.toml")
	original := []byte("[[project]]\npath=\"alpha\"\nname=\"Alpha\"\n\n[[project]]\npath=\"gamma\"\nname=\"Gamma\"\n")
	if err := os.WriteFile(tomlPath, original, 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if code := runAudit([]string{"-json", "-root", root}, &stdout, &stderr); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, stderr.String())
	}
	var report struct {
		Projects []struct {
			Path   string `json:"path"`
			Status string `json:"status"`
		} `json:"projects"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, stdout.String())
	}
	want := map[string]string{
		"alpha": "both",
		"beta":  "discovered_only",
		"gamma": "configured_only",
	}
	if len(report.Projects) != len(want) {
		t.Fatalf("projects = %+v", report.Projects)
	}
	for _, item := range report.Projects {
		if got := want[item.Path]; got != item.Status {
			t.Errorf("%s status = %q, want %q", item.Path, item.Status, got)
		}
	}

	after, err := os.ReadFile(tomlPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, original) {
		t.Fatalf("projects.toml changed:\n%s", after)
	}
}

func TestRunAuditWithoutConfigDoesNotCreateOne(t *testing.T) {
	root := t.TempDir()
	writeAuditFile(t, filepath.Join(root, "alpha", "CLAUDE.md"), "# alpha")

	var stdout, stderr bytes.Buffer
	if code := runAudit([]string{"-root", root}, &stdout, &stderr); code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, stderr.String())
	}
	if !bytes.Contains(stdout.Bytes(), []byte("discovered only: 1")) {
		t.Fatalf("stdout = %s", stdout.String())
	}
	if _, err := os.Stat(filepath.Join(root, "projects.toml")); !os.IsNotExist(err) {
		t.Fatalf("projects.toml was created: %v", err)
	}
}

func TestRunAuditJSONKeepsDiscoveryWhenConfigIsMalformed(t *testing.T) {
	root := t.TempDir()
	writeAuditFile(t, filepath.Join(root, "detected", "AGENTS.md"), "private marker body")
	tomlPath := filepath.Join(root, "projects.toml")
	original := []byte("[[project]\n")
	if err := os.WriteFile(tomlPath, original, 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if code := runAudit([]string{"-json", "-root", root}, &stdout, &stderr); code != 1 {
		t.Fatalf("code = %d, want 1; stderr = %s", code, stderr.String())
	}
	var report struct {
		Projects []struct {
			Path   string `json:"path"`
			Status string `json:"status"`
		} `json:"projects"`
		Warnings []struct {
			Code  string `json:"code"`
			Fatal bool   `json:"fatal"`
		} `json:"warnings"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, stdout.String())
	}
	if len(report.Projects) != 1 || report.Projects[0].Path != "detected" || report.Projects[0].Status != "discovered_only" {
		t.Fatalf("projects = %+v", report.Projects)
	}
	if len(report.Warnings) != 1 || report.Warnings[0].Code != "config_read_failed" || !report.Warnings[0].Fatal {
		t.Fatalf("warnings = %+v", report.Warnings)
	}
	if bytes.Contains(stdout.Bytes(), []byte(root)) {
		t.Fatalf("JSON leaked the absolute root: %s", stdout.String())
	}
	if bytes.Contains(stdout.Bytes(), []byte("private marker body")) {
		t.Fatalf("JSON leaked marker contents: %s", stdout.String())
	}
	after, err := os.ReadFile(tomlPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, original) {
		t.Fatalf("projects.toml changed: %q", after)
	}
}

func writeAuditFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
}
