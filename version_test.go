package main

import (
	"strings"
	"testing"
)

func TestVersionString_ContainsName(t *testing.T) {
	if got := versionString(); !strings.Contains(got, "projstat") {
		t.Fatalf("versionString missing name: %q", got)
	}
}

func TestVersionString_UsesLdflagsVersion(t *testing.T) {
	old := version
	version = "9.9.9"
	t.Cleanup(func() { version = old })
	if got := versionString(); !strings.Contains(got, "9.9.9") {
		t.Fatalf("expected ldflags version in output: %q", got)
	}
}
