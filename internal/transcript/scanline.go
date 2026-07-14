package transcript

import (
	"bufio"
	"errors"
	"io"
	"os"
	"time"
)

// maxLineBytes caps one JSONL record we are willing to keep. The number is
// measured, not guessed, and it has a floor and a ceiling.
//
// The floor is Codex's session_meta: it is the first line of every rollout and
// the only place the cwd and the thread source live, so skipping it loses the
// session entirely. It carries the base instructions inline and runs to ~22 KiB
// today. A 64 KiB cap would leave that three-fold headroom, and a longer system
// prompt would silently erase every Codex session from the board.
//
// The ceiling is Claude's file-history snapshots and hook attachments, measured
// up to ~500 KiB. Nothing we read is ever in one — the cwd and the first prompt
// are a few KiB — so they should be skipped rather than assembled in memory.
//
// 256 KiB sits between the two with an order of magnitude over what we must
// parse and well under what we must not.
const maxLineBytes = 256 << 10 // 256 KiB

// readBufBytes sizes the reader's buffer. It is deliberately smaller than
// maxLineBytes: readLine already stitches a line across chunks, so the buffer
// only has to be large enough that the common record (a few KiB) arrives whole,
// not large enough to hold the largest record we are willing to keep.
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
