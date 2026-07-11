// Package eventstore appends hook events to hour-segmented JSONL files and
// reads them back.
//
// Writers derive the segment name from the event timestamp, open it with
// O_APPEND, write one line with one Write, and close. There is no locking, no
// rename, and no in-place rewrite. That is deliberate: replacing an active log
// via rename silently destroys data, because a writer that opened the file
// before the rename keeps writing into the unlinked inode — the write succeeds,
// the process exits 0, and the events are simply gone. Segmenting by time
// removes the race instead of trying to synchronize it. Retention deletes whole
// past segments; the active segment is never touched.
package eventstore

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/4ltena/projstat/internal/event"
)

const segmentLayout = "20060102-15"

// SegmentName maps a unix timestamp to its segment file name.
func SegmentName(ts int64) string {
	return time.Unix(ts, 0).UTC().Format(segmentLayout) + ".jsonl"
}

// Append writes one event as a single line into the segment for e.TS.
func Append(dir string, e event.Event) error {
	line, err := event.MarshalLine(e)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(dir, SegmentName(e.TS))
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	n, err := f.Write(line)
	if err != nil {
		return err
	}
	if n < len(line) {
		return io.ErrShortWrite
	}
	return nil
}

// ParseSegment decodes complete lines from b.
//
// consumed is the offset just past the last '\n'. Bytes after it are a line the
// writer has not finished yet: they are neither returned nor counted as corrupt,
// and the caller must not advance past them. A line that IS newline-terminated
// but fails to parse is corrupt and is counted.
func ParseSegment(b []byte) (evs []event.Event, corrupt int, consumed int) {
	last := bytes.LastIndexByte(b, '\n')
	if last < 0 {
		return nil, 0, 0
	}
	consumed = last + 1
	for _, line := range bytes.Split(b[:consumed], []byte{'\n'}) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var e event.Event
		if err := json.Unmarshal(line, &e); err != nil || e.Ev == "" {
			corrupt++
			continue
		}
		evs = append(evs, e)
	}
	return evs, corrupt, consumed
}

// ReadAll reads every segment in dir. A missing dir is not an error: it is the
// normal state before the hook is installed.
func ReadAll(dir string) (evs []event.Event, corrupt int, err error) {
	names, err := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if err != nil {
		return nil, 0, err
	}
	sort.Strings(names)
	for _, name := range names {
		b, err := os.ReadFile(name)
		if err != nil {
			continue // a segment removed under us is not fatal
		}
		e, c, _ := ParseSegment(b)
		evs = append(evs, e...)
		corrupt += c
	}
	return evs, corrupt, nil
}

// Prune deletes segments older than retentionDays. The segment for now is
// always kept: a writer may still be appending to it.
func Prune(dir string, now time.Time, retentionDays int) (removed int, err error) {
	names, err := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if err != nil {
		return 0, err
	}
	active := SegmentName(now.Unix())
	cutoff := now.AddDate(0, 0, -retentionDays)
	for _, name := range names {
		base := filepath.Base(name)
		if base == active {
			continue
		}
		stamp, err := time.ParseInLocation(segmentLayout, base[:len(base)-len(".jsonl")], time.UTC)
		if err != nil {
			continue // not ours; leave it alone
		}
		if stamp.Before(cutoff) {
			if err := os.Remove(name); err == nil {
				removed++
			}
		}
	}
	return removed, nil
}
