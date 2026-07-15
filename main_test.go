package main

import (
	"testing"

	"github.com/4ltena/projstat/internal/config"
)

func TestShouldEnableTerminal(t *testing.T) {
	on := config.TerminalConfig{Enabled: true}
	off := config.TerminalConfig{Enabled: false}

	tests := []struct {
		name      string
		noTerm    bool
		cfg       config.TerminalConfig
		supported bool
		want      bool
	}{
		{name: "default on", cfg: on, supported: true, want: true},
		{name: "flag wins over config", noTerm: true, cfg: on, supported: true, want: false},
		{name: "config off", cfg: off, supported: true, want: false},
		{name: "unsupported platform", cfg: on, supported: false, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := shouldEnableTerminal(tt.noTerm, tt.cfg, tt.supported); got != tt.want {
				t.Errorf("= %v, want %v", got, tt.want)
			}
		})
	}
}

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
