package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"

	"github.com/4ltena/projstat/internal/term"
)

type openReq struct {
	Project   string `json:"project"`
	Engine    string `json:"engine"`
	SessionID string `json:"sessionId"`
}

// handleTerm routes /api/term and /api/term/{id}[/ws]. The guard has already
// checked the token and the Origin.
func (s *Server) handleTerm(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/term")
	rest = strings.Trim(rest, "/")
	if rest == "batches" || strings.HasPrefix(rest, "batches/") {
		s.handleTermBatch(w, r, strings.TrimPrefix(rest, "batches"))
		return
	}

	switch {
	case rest == "" && r.Method == http.MethodPost:
		s.openTerm(w, r)
	case rest == "" && r.Method == http.MethodGet:
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		json.NewEncoder(w).Encode(s.terms.List())
	case strings.HasSuffix(rest, "/ws") && r.Method == http.MethodGet:
		s.bridgeTerm(w, r, strings.TrimSuffix(rest, "/ws"))
	case rest != "" && r.Method == http.MethodDelete:
		if lease := r.URL.Query().Get("lease"); lease != "" {
			result, err := s.terms.CloseIfLease(rest, lease)
			if err != nil {
				http.Error(w, "no such terminal", http.StatusNotFound)
				return
			}
			switch result {
			case term.LeaseClosed:
				w.WriteHeader(http.StatusNoContent)
			case term.LeaseReleased:
				w.WriteHeader(http.StatusAccepted)
			default:
				http.Error(w, "terminal already claimed", http.StatusConflict)
			}
			return
		}
		if err := s.terms.Close(rest); err != nil {
			http.Error(w, "no such terminal", http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "not found", http.StatusNotFound)
	}
}

// openTerm starts a terminal in a configured project's directory.
//
// The body names a project key, never a path. The absolute directory is looked
// up in projects.toml here, on the server: an API that takes a cwd from the
// browser is an API that runs a shell anywhere on the disk.
func (s *Server) openTerm(w http.ResponseWriter, r *http.Request) {
	var req openReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	dir, ok := s.projectDir(req.Project)
	if !ok {
		http.Error(w, "no such project", http.StatusNotFound)
		return
	}

	t, created, cleanupLease, err := s.terms.OpenOrGet(term.Spec{
		Project:   req.Project,
		Dir:       dir,
		Engine:    term.Engine(req.Engine),
		SessionID: req.SessionID,
	})
	switch {
	case errors.Is(err, term.ErrTooMany):
		http.Error(w, "too many terminals", http.StatusTooManyRequests)
		return
	case errors.Is(err, term.ErrBadEngine), errors.Is(err, term.ErrBadID):
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	case errors.Is(err, term.ErrUnsupported):
		http.Error(w, "terminals are not supported on this platform", http.StatusNotImplemented)
		return
	case err != nil:
		http.Error(w, "cannot open a terminal", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(map[string]any{
		"id": t.ID(), "created": created, "cleanupLease": cleanupLease,
	})
}

type inFrame struct {
	T    string `json:"t"`
	D    string `json:"d"`
	Cols uint16 `json:"cols"`
	Rows uint16 `json:"rows"`
}

// bridgeTerm pipes one WebSocket onto one PTY.
//
// OriginPatterns is set even though guardTerm already checked Origin: relying on
// a single check for the one thing that turns a dashboard into a remote shell is
// not a place to be clever.
func (s *Server) bridgeTerm(w http.ResponseWriter, r *http.Request, id string) {
	t, ok := s.terms.Claim(id)
	if !ok {
		http.Error(w, "no such terminal", http.StatusNotFound)
		return
	}

	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		OriginPatterns: []string{
			"127.0.0.1:" + strconv.Itoa(s.port),
			"localhost:" + strconv.Itoa(s.port),
		},
	})
	if err != nil {
		return
	}
	defer c.CloseNow()
	c.SetReadLimit(1 << 20)

	// websocket.Accept hijacks the connection, so r.Context() is NOT cancelled
	// when the peer's TCP connection drops — only when the handler returns, which
	// is circular. A crashed tab or a dropped network would otherwise leave this
	// handler's write loop parked in its select forever, holding a subscription;
	// and while a subscription is held the term never reports idle, so the reaper
	// never reclaims it either. Repeated drops would exhaust Max and 429 the user
	// out of their own terminals. readGone is how the read goroutine, which does
	// notice the drop, wakes the write loop.
	ctx, cancelCtx := context.WithCancel(r.Context())
	defer cancelCtx()

	backlog, out, cancel := t.Subscribe()
	defer cancel()

	// Writes use a background deadline, not ctx: a write must be able to time out
	// and tear the connection down even after ctx is cancelled, which is exactly
	// the disconnect path we are handling.
	send := func(f map[string]any) bool {
		b, err := json.Marshal(f)
		if err != nil {
			return false
		}
		wctx, wcancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer wcancel()
		return c.Write(wctx, websocket.MessageText, b) == nil
	}

	if len(backlog) > 0 {
		if !send(map[string]any{"t": "out", "d": base64.StdEncoding.EncodeToString(backlog)}) {
			return
		}
	}

	readGone := make(chan struct{})
	go func() {
		defer close(readGone)
		defer c.CloseNow()
		for {
			_, msg, err := c.Read(ctx)
			if err != nil {
				return
			}
			var f inFrame
			if json.Unmarshal(msg, &f) != nil {
				continue
			}
			switch f.T {
			case "in":
				d, err := base64.StdEncoding.DecodeString(f.D)
				if err != nil {
					continue
				}
				if _, err := t.Write(d); err != nil {
					return
				}
			case "resize":
				if f.Cols > 0 && f.Rows > 0 {
					_ = t.Resize(f.Cols, f.Rows)
				}
			}
		}
	}()

	for {
		select {
		case <-ctx.Done():
			return
		case <-readGone:
			// The peer went away. Read detected it; the write loop would not.
			return
		case <-t.Done():
			send(map[string]any{"t": "exit", "code": t.ExitCode()})
			c.Close(websocket.StatusNormalClosure, "exited")
			return
		case b, ok := <-out:
			if !ok {
				send(map[string]any{"t": "exit", "code": t.ExitCode()})
				c.Close(websocket.StatusNormalClosure, "exited")
				return
			}
			if !send(map[string]any{"t": "out", "d": base64.StdEncoding.EncodeToString(b)}) {
				return
			}
		}
	}
}
