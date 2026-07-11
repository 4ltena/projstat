package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/4ltena/projstat/internal/eventstore"
	"github.com/4ltena/projstat/internal/paths"
)

func withStateHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("PROJSTAT_HOME", home)
	return home
}

func TestRunHookAppendsEvent(t *testing.T) {
	home := withStateHome(t)
	in := `{"hook_event_name":"Stop","session_id":"s1","cwd":"/tmp/x","prompt_id":"p1"}`

	var stderr bytes.Buffer
	code := runHook([]string{"--event=Stop", "--no-notify"}, strings.NewReader(in), &stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}

	evs, corrupt, err := eventstore.ReadAll(paths.EventsDir(home))
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 1 || corrupt != 0 {
		t.Fatalf("got %d events / %d corrupt, want 1/0", len(evs), corrupt)
	}
	if evs[0].SID != "s1" || evs[0].Ev != "Stop" {
		t.Fatalf("bad event: %+v", evs[0])
	}
}

// フックが非0で終わると Claude Code の停止をブロックしてしまう。
// どんな入力でも0を返すことを機械的に守らせる。
func TestRunHookAlwaysExitsZero(t *testing.T) {
	withStateHome(t)
	cases := []struct {
		name  string
		args  []string
		stdin string
	}{
		{"malformed json", []string{"--event=Stop", "--no-notify"}, `{not json`},
		{"empty stdin", []string{"--event=Stop", "--no-notify"}, ``},
		{"missing session id", []string{"--event=Stop", "--no-notify"}, `{"cwd":"/x"}`},
		{"unknown flag", []string{"--bogus", "--no-notify"}, `{}`},
		{"no event flag", []string{"--no-notify"}, `{"session_id":"s","cwd":"/x"}`},
		{"huge input", []string{"--event=Stop", "--no-notify"}, strings.Repeat("x", 3<<20)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var stderr bytes.Buffer
			if code := runHook(c.args, strings.NewReader(c.stdin), &stderr); code != 0 {
				t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, stderr.String())
			}
		})
	}
}

// --event が無いときはペイロードの hook_event_name をイベント名に採用するが、
// event.MarshalLine は Ev を切り詰められない。巨大な hook_event_name をそのまま
// 通すと無限ループになり、フックが返らなくなる。返らないフックは非0終了より悪い。
func TestRunHookRejectsOversizeEventName(t *testing.T) {
	withStateHome(t)
	in := `{"hook_event_name":"` + strings.Repeat("E", 8192) + `","session_id":"s1","cwd":"/tmp/x"}`

	done := make(chan int, 1)
	go func() {
		var stderr bytes.Buffer
		done <- runHook([]string{"--no-notify"}, strings.NewReader(in), &stderr)
	}()
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("exit code = %d, want 0", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("runHook did not return: an oversize event name spins forever in event.MarshalLine")
	}
}

// 終了コード0の stdout は Claude のコンテキストに注入される。1バイトも書いてはならない。
func TestRunHookWritesNothingToStdout(t *testing.T) {
	withStateHome(t)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	orig := os.Stdout
	os.Stdout = w
	t.Cleanup(func() { os.Stdout = orig })

	var stderr bytes.Buffer
	runHook([]string{"--event=Stop", "--no-notify"}, strings.NewReader(`{"session_id":"s","cwd":"/x"}`), &stderr)
	runHook([]string{"--bogus"}, strings.NewReader(`{oops`), &stderr)

	w.Close()
	var out bytes.Buffer
	if _, err := out.ReadFrom(r); err != nil {
		t.Fatal(err)
	}
	os.Stdout = orig
	if out.Len() != 0 {
		t.Fatalf("hook wrote %d bytes to stdout; that data is injected into Claude's context: %q", out.Len(), out.String())
	}
}

func TestRunHookDropsSubagentEvents(t *testing.T) {
	home := withStateHome(t)
	in := `{"hook_event_name":"PreToolUse","session_id":"s1","cwd":"/tmp/x","agent_id":"sub-1","tool_name":"Bash"}`
	var stderr bytes.Buffer
	if code := runHook([]string{"--event=PreToolUse", "--no-notify"}, strings.NewReader(in), &stderr); code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	evs, _, _ := eventstore.ReadAll(paths.EventsDir(home))
	if len(evs) != 0 {
		t.Fatalf("subagent event was recorded: %+v", evs)
	}
	if _, err := os.Stat(filepath.Join(home, "events")); err == nil {
		// ディレクトリが作られるのは許容する。行が無ければよい。
		_ = err
	}
}
