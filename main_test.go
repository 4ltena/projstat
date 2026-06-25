package main

import "testing"

func TestMustResolveRoot_EnvOverride(t *testing.T) {
	t.Setenv("PROJSTAT_ROOT", "/tmp/somewhere")
	if got := mustResolveRoot(""); got != "/tmp/somewhere" {
		t.Fatalf("env override: got %q", got)
	}
}

func TestMustResolveRoot_FlagOverride(t *testing.T) {
	t.Setenv("PROJSTAT_ROOT", "/tmp/env")
	if got := mustResolveRoot("/tmp/flag"); got != "/tmp/flag" {
		t.Fatalf("flag override: got %q", got)
	}
}

func TestShouldOpenBrowser(t *testing.T) {
	if shouldOpenBrowser(true, "", true) {
		t.Error("-no-browser must suppress")
	}
	if shouldOpenBrowser(false, "true", true) {
		t.Error("CI must suppress")
	}
	if shouldOpenBrowser(false, "", false) {
		t.Error("non-TTY must suppress")
	}
	if !shouldOpenBrowser(false, "", true) {
		t.Error("interactive default must open")
	}
}
