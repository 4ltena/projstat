package transcript

import (
	"bufio"
	"errors"
	"io"
	"os"
	"time"
)

// maxLineBytes caps one JSONL record we are willing to keep. Codex writes a
// `world_state` record and Claude writes hook attachments that blow past this;
// 64 KiB is also where bufio.Scanner's default buffer gives up, which is where
// the limit comes from. Such records are never the ones we want — the session
// header and the user's prompt are small — so the cap doubles as a filter.
const maxLineBytes = 64 << 10 // 64 KiB

// readBufBytes sizes the read buffer. Holding it equal to maxLineBytes means a
// keepable line is normally assembled from one or two chunks.
const readBufBytes = 64 << 10

// head returns up to maxLines lines from path, plus the file's mtime.
//
// A line longer than maxLineBytes is drained and skipped, not fatal. Aborting on
// it would drop everything after it — including, in Codex rollouts, the user's
// actual first message, which sits behind the giant world_state record.
func head(path string, maxLines int) ([][]byte, time.Time, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, time.Time{}, err
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil {
		return nil, time.Time{}, err
	}

	r := bufio.NewReaderSize(f, readBufBytes)

	var out [][]byte
	for len(out) < maxLines {
		line, skipped, err := readLine(r)
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, time.Time{}, err
		}
		if skipped || len(line) == 0 {
			continue
		}
		out = append(out, line)
	}
	return out, fi.ModTime(), nil
}

// readLine reads one line, stripped of its trailing newline.
//
// An overlong line is consumed all the way to its end and reported with
// skipped=true, leaving the reader exactly on the start of the next line: stop
// reading partway and the tail of the giant record would masquerade as a record
// of its own. Bytes past the cap are never accumulated, so such a line costs no
// memory.
func readLine(r *bufio.Reader) (line []byte, skipped bool, err error) {
	var buf []byte
	total := 0
	over := false

	for {
		chunk, err := r.ReadSlice('\n')
		total += len(chunk)
		if total > maxLineBytes {
			over = true
			buf = nil // drop what we held: this line is going in the bin
		}
		if !over {
			buf = append(buf, chunk...) // copies out of the reader's buffer
		}

		switch {
		case errors.Is(err, bufio.ErrBufferFull):
			continue // the line spans chunks; read on until the newline
		case err != nil:
			if total == 0 {
				return nil, false, err // nothing left to read
			}
			if !errors.Is(err, io.EOF) {
				return nil, false, err
			}
			// Final line, unterminated by a newline.
			if over {
				return nil, true, nil
			}
			return trimEOL(buf), false, nil
		case over:
			return nil, true, nil
		default:
			return trimEOL(buf), false, nil
		}
	}
}

// trimEOL strips a trailing "\n" or "\r\n".
func trimEOL(b []byte) []byte {
	if n := len(b); n > 0 && b[n-1] == '\n' {
		b = b[:n-1]
	}
	if n := len(b); n > 0 && b[n-1] == '\r' {
		b = b[:n-1]
	}
	return b
}
