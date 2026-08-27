package main

import (
	"testing"
)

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
