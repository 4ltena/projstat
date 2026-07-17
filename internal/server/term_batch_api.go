package server

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/4ltena/projstat/internal/term"
)

const (
	maxBatchProjects     = 256
	maxBatchRequestBytes = 64 << 10
)

type openBatchReq struct {
	Projects []string `json:"projects"`
}

type batchInputReq struct {
	TerminalIDs []string `json:"terminalIds"`
	Data        string   `json:"data"`
}

func (s *Server) handleTermBatch(w http.ResponseWriter, r *http.Request, rest string) {
	rest = strings.Trim(rest, "/")
	switch {
	case rest == "" && r.Method == http.MethodPost:
		s.openTermBatch(w, r)
	case rest == "" && r.Method == http.MethodGet:
		writeTermJSON(w, http.StatusOK, s.terms.ListBatches())
	case rest != "" && !strings.Contains(rest, "/") && r.Method == http.MethodDelete:
		s.closeTermBatch(w, rest)
	case strings.HasSuffix(rest, "/input") && strings.Count(rest, "/") == 1 && r.Method == http.MethodPost:
		s.writeTermBatch(w, r, strings.TrimSuffix(rest, "/input"))
	default:
		http.Error(w, "not found", http.StatusNotFound)
	}
}

func (s *Server) openTermBatch(w http.ResponseWriter, r *http.Request) {
	var req openBatchReq
	if !decodeTermJSON(w, r, &req) {
		return
	}
	if len(req.Projects) == 0 || len(req.Projects) > maxBatchProjects {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	seen := make(map[string]struct{}, len(req.Projects))
	specs := make([]term.Spec, 0, len(req.Projects))
	for _, project := range req.Projects {
		if project == "" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if _, ok := seen[project]; ok {
			http.Error(w, "duplicate project", http.StatusBadRequest)
			return
		}
		seen[project] = struct{}{}
		dir, ok := s.projectDir(project)
		if !ok {
			http.Error(w, "no such project", http.StatusBadRequest)
			return
		}
		specs = append(specs, term.Spec{Project: project, Dir: dir, Engine: term.EngineShell})
	}

	batch, err := s.terms.OpenBatch(specs)
	switch {
	case errors.Is(err, term.ErrTooMany):
		used, limit := s.terms.Capacity()
		available := limit - used
		if available < 0 {
			available = 0
		}
		writeTermJSON(w, http.StatusTooManyRequests, map[string]any{
			"error": "too_many_terminals", "required": len(specs),
			"available": available, "limit": limit,
		})
		return
	case errors.Is(err, term.ErrEmptyBatch), errors.Is(err, term.ErrDuplicateTarget),
		errors.Is(err, term.ErrBadEngine), errors.Is(err, term.ErrBadID):
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	case errors.Is(err, term.ErrUnsupported):
		http.Error(w, "terminals are not supported on this platform", http.StatusNotImplemented)
		return
	case err != nil:
		http.Error(w, "cannot open terminal batch", http.StatusInternalServerError)
		return
	}

	writeTermJSON(w, http.StatusCreated, batch)
}

func (s *Server) writeTermBatch(w http.ResponseWriter, r *http.Request, batchID string) {
	if batchID == "" {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	var req batchInputReq
	if !decodeTermJSON(w, r, &req) {
		return
	}
	if len(req.TerminalIDs) == 0 || len(req.TerminalIDs) > maxBatchProjects || req.Data == "" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	data, err := base64.StdEncoding.DecodeString(req.Data)
	if err != nil || len(data) == 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if len(data) > term.MaxBatchInputBytes {
		http.Error(w, "input too large", http.StatusRequestEntityTooLarge)
		return
	}

	results, err := s.terms.WriteBatch(batchID, req.TerminalIDs, data)
	switch {
	case errors.Is(err, term.ErrNoSuchBatch):
		http.Error(w, "no such batch", http.StatusNotFound)
		return
	case errors.Is(err, term.ErrInputTooLarge):
		http.Error(w, "input too large", http.StatusRequestEntityTooLarge)
		return
	case errors.Is(err, term.ErrEmptyBatch), errors.Is(err, term.ErrDuplicateTarget), errors.Is(err, term.ErrNotInBatch):
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	case err != nil:
		http.Error(w, "cannot write terminal batch", http.StatusInternalServerError)
		return
	}
	writeTermJSON(w, http.StatusOK, map[string]any{"results": results})
}

func (s *Server) closeTermBatch(w http.ResponseWriter, batchID string) {
	results, err := s.terms.CloseBatch(batchID)
	if errors.Is(err, term.ErrNoSuchBatch) {
		http.Error(w, "no such batch", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "cannot close terminal batch", http.StatusInternalServerError)
		return
	}
	writeTermJSON(w, http.StatusOK, map[string]any{"results": results})
}

func decodeTermJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBatchRequestBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return false
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		http.Error(w, "bad request", http.StatusBadRequest)
		return false
	}
	return true
}

func writeTermJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
