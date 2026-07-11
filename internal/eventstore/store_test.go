package eventstore

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/4ltena/projstat/internal/event"
)

func ev(ts int64, sid string) event.Event {
	return event.Event{V: event.SchemaVersion, Ev: event.EvStop, TS: ts, SID: sid, CWD: "/w"}
}

func TestAppendThenReadAll(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 3; i++ {
		if err := Append(dir, ev(1752210000+int64(i), "s1")); err != nil {
			t.Fatalf("Append: %v", err)
		}
	}
	evs, corrupt, err := ReadAll(dir)
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if len(evs) != 3 || corrupt != 0 {
		t.Fatalf("got %d events / %d corrupt, want 3/0", len(evs), corrupt)
	}
}

func TestAppendUsesOwnerOnlyPermissions(t *testing.T) {
	dir := t.TempDir()
	if err := Append(dir, ev(1752210000, "s1")); err != nil {
		t.Fatalf("Append: %v", err)
	}
	fi, err := os.Stat(filepath.Join(dir, SegmentName(1752210000)))
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("segment mode = %v, want 0600", fi.Mode().Perm())
	}
}

// 未終端の末尾行はオフセットを進めず、破損としても数えない。
// これが崩れると、書き込み途中の行を読んだだけでイベントが恒久的に消える。
func TestParseSegmentDoesNotConsumeUnterminatedTail(t *testing.T) {
	complete := `{"v":1,"ev":"Stop","ts":1,"sid":"a","cwd":"/w"}` + "\n"
	partial := `{"v":1,"ev":"Stop","ts":2,"sid":"b"`
	evs, corrupt, consumed := ParseSegment([]byte(complete + partial))
	if len(evs) != 1 {
		t.Fatalf("got %d events, want 1 (the partial tail must not be returned)", len(evs))
	}
	if corrupt != 0 {
		t.Fatalf("got %d corrupt, want 0 (an unterminated tail is incomplete, not corrupt)", corrupt)
	}
	if consumed != len(complete) {
		t.Fatalf("consumed = %d, want %d (offset must stop at the last newline)", consumed, len(complete))
	}
}

// 改行で終端されているのにパースできない行だけが破損である。
func TestParseSegmentCountsTerminatedGarbageAsCorrupt(t *testing.T) {
	in := `{"v":1,"ev":"Stop","ts":1,"sid":"a","cwd":"/w"}` + "\n" + "not json\n"
	evs, corrupt, consumed := ParseSegment([]byte(in))
	if len(evs) != 1 || corrupt != 1 {
		t.Fatalf("got %d events / %d corrupt, want 1/1", len(evs), corrupt)
	}
	if consumed != len(in) {
		t.Fatalf("consumed = %d, want %d", consumed, len(in))
	}
}

func TestConcurrentAppendsDoNotTearLines(t *testing.T) {
	dir := t.TempDir()
	const writers, each = 16, 40
	var wg sync.WaitGroup
	for w := 0; w < writers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < each; i++ {
				// 同一セグメントへ集中させるため ts は固定する
				if err := Append(dir, ev(1752210000, "s")); err != nil {
					t.Errorf("Append: %v", err)
				}
			}
		}(w)
	}
	wg.Wait()

	evs, corrupt, err := ReadAll(dir)
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if corrupt != 0 {
		t.Fatalf("%d corrupt lines after concurrent appends; lines were torn", corrupt)
	}
	if len(evs) != writers*each {
		t.Fatalf("got %d events, want %d", len(evs), writers*each)
	}
}

func TestPruneRemovesOldSegmentsButNotTheActiveOne(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 7, 11, 15, 0, 0, 0, time.UTC)
	old := now.AddDate(0, 0, -40).Unix()
	recent := now.AddDate(0, 0, -1).Unix()

	if err := Append(dir, ev(old, "old")); err != nil {
		t.Fatal(err)
	}
	if err := Append(dir, ev(recent, "recent")); err != nil {
		t.Fatal(err)
	}
	if err := Append(dir, ev(now.Unix(), "active")); err != nil {
		t.Fatal(err)
	}

	removed, err := Prune(dir, now, 30)
	if err != nil {
		t.Fatalf("Prune: %v", err)
	}
	if removed != 1 {
		t.Fatalf("removed = %d, want 1", removed)
	}
	if _, err := os.Stat(filepath.Join(dir, SegmentName(now.Unix()))); err != nil {
		t.Fatalf("the active segment must never be removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, SegmentName(recent))); err != nil {
		t.Fatalf("a segment inside the retention window must survive: %v", err)
	}
}
