package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRunTUI_HelpDoesNotStartTheUI(t *testing.T) {
	var out, errOut bytes.Buffer
	code := runTUI([]string{"-h"}, &out, &errOut)
	if code != 0 {
		t.Errorf("exit = %d, want 0", code)
	}
	if !strings.Contains(errOut.String()+out.String(), "-root") {
		t.Errorf("help should document -root, got %q %q", out.String(), errOut.String())
	}
}

func TestRunTUI_RefusesAnUnknownFlag(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := runTUI([]string{"-nope"}, &out, &errOut); code == 0 {
		t.Error("an unknown flag must not exit 0")
	}
}
