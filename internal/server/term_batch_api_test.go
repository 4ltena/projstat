//go:build !windows

package server

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/4ltena/projstat/internal/config"
	"github.com/4ltena/projstat/internal/term"
)

func newBatchTermServer(t *testing.T, max int) (*httptest.Server, *term.Manager, string) {
	t.Helper()
	root := t.TempDir()
	projects := []config.Project{{Path: "a", Name: "a"}, {Path: "b", Name: "b"}, {Path: "c", Name: "c"}}
	for _, project := range projects {
		if err := os.MkdirAll(filepath.Join(root, project.Path), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mgr := term.NewManager(term.Options{Max: max, IdleTimeout: time.Hour, Scrollback: 4096, Grace: 100 * time.Millisecond})
	t.Cleanup(mgr.CloseAll)
	s := New(root, nil, config.Config{Projects: projects}, Meta{}, Options{Terms: mgr, Token: testToken, Port: 7777})
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return ts, mgr, root
}

func batchRequest(t *testing.T, ts *httptest.Server, method, path, body, token, origin string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func createBatch(t *testing.T, ts *httptest.Server, projects ...string) term.BatchInfo {
	t.Helper()
	body, err := json.Marshal(map[string]any{"projects": projects})
	if err != nil {
		t.Fatal(err)
	}
	resp := batchRequest(t, ts, http.MethodPost, "/api/term/batches", string(body), testToken, "http://127.0.0.1:7777")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("create status = %d, body = %s", resp.StatusCode, raw)
	}
	var batch term.BatchInfo
	if err := json.NewDecoder(resp.Body).Decode(&batch); err != nil {
		t.Fatal(err)
	}
	return batch
}

func TestTermBatchRequiresTokenAndOrigin(t *testing.T) {
	ts, _, _ := newBatchTermServer(t, 4)

	resp := batchRequest(t, ts, http.MethodPost, "/api/term/batches", `{"projects":["a"]}`, "", "http://127.0.0.1:7777")
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("missing token status = %d, want 401", resp.StatusCode)
	}

	resp = batchRequest(t, ts, http.MethodPost, "/api/term/batches", `{"projects":["a"]}`, testToken, "http://evil.example.com")
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("foreign origin status = %d, want 403", resp.StatusCode)
	}
}

func TestCreateAndListTermBatch(t *testing.T) {
	ts, mgr, root := newBatchTermServer(t, 4)
	resp := batchRequest(t, ts, http.MethodPost, "/api/term/batches", `{"projects":["b","a"]}`, testToken, "http://127.0.0.1:7777")
	raw, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", resp.StatusCode, raw)
	}
	if strings.Contains(string(raw), root) {
		t.Fatalf("response exposed the server cwd: %s", raw)
	}
	var batch term.BatchInfo
	if err := json.Unmarshal(raw, &batch); err != nil {
		t.Fatal(err)
	}
	if len(batch.Terminals) != 2 || batch.Terminals[0].Project != "a" || batch.Terminals[1].Project != "b" {
		t.Fatalf("batch terminals = %#v, want sorted a,b", batch.Terminals)
	}
	for _, info := range mgr.List() {
		if info.BatchID != batch.ID {
			t.Errorf("terminal %q BatchID = %q, want %q", info.ID, info.BatchID, batch.ID)
		}
	}

	resp = batchRequest(t, ts, http.MethodGet, "/api/term/batches", "", testToken, "")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list status = %d", resp.StatusCode)
	}
	var batches []term.BatchInfo
	if err := json.NewDecoder(resp.Body).Decode(&batches); err != nil {
		t.Fatal(err)
	}
	if len(batches) != 1 || batches[0].ID != batch.ID {
		t.Fatalf("batches = %#v", batches)
	}
}

func TestCreateTermBatchRejectsInvalidProjectsWithoutStarting(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
	}{
		{name: "empty", body: `{"projects":[]}`},
		{name: "duplicate", body: `{"projects":["a","a"]}`},
		{name: "unknown", body: `{"projects":["../../etc"]}`},
		{name: "unknown field", body: `{"projects":["a"],"engine":"claude"}`},
		{name: "trailing object", body: `{"projects":["a"]}{}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ts, mgr, _ := newBatchTermServer(t, 4)
			resp := batchRequest(t, ts, http.MethodPost, "/api/term/batches", tc.body, testToken, "http://127.0.0.1:7777")
			resp.Body.Close()
			if resp.StatusCode != http.StatusBadRequest {
				t.Errorf("status = %d, want 400", resp.StatusCode)
			}
			if got := len(mgr.List()); got != 0 {
				t.Fatalf("invalid request started %d terminals", got)
			}
		})
	}
}

func TestCreateTermBatchReportsCapacityWithoutPartialStart(t *testing.T) {
	ts, mgr, _ := newBatchTermServer(t, 1)
	resp := batchRequest(t, ts, http.MethodPost, "/api/term/batches", `{"projects":["a","b"]}`, testToken, "http://127.0.0.1:7777")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429", resp.StatusCode)
	}
	var body struct {
		Required  int `json:"required"`
		Available int `json:"available"`
		Limit     int `json:"limit"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.Required != 2 || body.Available != 1 || body.Limit != 1 {
		t.Fatalf("capacity = %#v", body)
	}
	if got := len(mgr.List()); got != 0 {
		t.Fatalf("capacity failure started %d terminals", got)
	}
}

func TestWriteTermBatchSendsExactBytesAndRedactsInput(t *testing.T) {
	ts, mgr, root := newBatchTermServer(t, 3)
	batch := createBatch(t, ts, "b", "a")

	outputs := make(map[string]<-chan []byte, len(batch.Terminals))
	ids := make([]string, 0, len(batch.Terminals))
	for i := len(batch.Terminals) - 1; i >= 0; i-- {
		info := batch.Terminals[i]
		tm, ok := mgr.Get(info.ID)
		if !ok {
			t.Fatalf("terminal %q disappeared", info.ID)
		}
		_, out, cancel := tm.Subscribe()
		t.Cleanup(cancel)
		outputs[info.Project] = out
		ids = append(ids, info.ID)
	}

	input := []byte("printf 'BATCH_API_MARKER\\n'\n")
	payload, err := json.Marshal(map[string]any{
		"terminalIds": ids,
		"data":        base64.StdEncoding.EncodeToString(input),
	})
	if err != nil {
		t.Fatal(err)
	}
	resp := batchRequest(t, ts, http.MethodPost, "/api/term/batches/"+batch.ID+"/input", string(payload), testToken, "http://127.0.0.1:7777")
	raw, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, body = %s", resp.StatusCode, raw)
	}
	if strings.Contains(string(raw), "BATCH_API_MARKER") || strings.Contains(string(raw), root) {
		t.Fatalf("response exposed input or cwd: %s", raw)
	}
	var body struct {
		Results []term.BatchWriteResult `json:"results"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Results) != 2 || body.Results[0].Project != "a" || body.Results[1].Project != "b" {
		t.Fatalf("results = %#v", body.Results)
	}
	for _, result := range body.Results {
		if result.Status != term.BatchWriteWritten || result.Written != len(input) {
			t.Errorf("result = %#v", result)
		}
		waitForBatchOutput(t, outputs[result.Project], "BATCH_API_MARKER")
	}
}

func TestWriteTermBatchValidatesScopeAndPayload(t *testing.T) {
	ts, _, _ := newBatchTermServer(t, 3)
	one := createBatch(t, ts, "a")
	two := createBatch(t, ts, "b")
	validData := base64.StdEncoding.EncodeToString([]byte(":"))
	largeData := base64.StdEncoding.EncodeToString(make([]byte, term.MaxBatchInputBytes+1))

	for _, tc := range []struct {
		name   string
		batch  string
		body   string
		status int
	}{
		{name: "missing ids", batch: one.ID, body: `{"terminalIds":[],"data":"Og=="}`, status: 400},
		{name: "bad base64", batch: one.ID, body: `{"terminalIds":["` + one.Terminals[0].ID + `"],"data":"%%%"}`, status: 400},
		{name: "foreign terminal", batch: one.ID, body: `{"terminalIds":["` + two.Terminals[0].ID + `"],"data":"` + validData + `"}`, status: 400},
		{name: "duplicate terminal", batch: one.ID, body: `{"terminalIds":["` + one.Terminals[0].ID + `","` + one.Terminals[0].ID + `"],"data":"` + validData + `"}`, status: 400},
		{name: "missing batch", batch: "missing", body: `{"terminalIds":["` + one.Terminals[0].ID + `"],"data":"` + validData + `"}`, status: 404},
		{name: "too large", batch: one.ID, body: `{"terminalIds":["` + one.Terminals[0].ID + `"],"data":"` + largeData + `"}`, status: 413},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := batchRequest(t, ts, http.MethodPost, "/api/term/batches/"+tc.batch+"/input", tc.body, testToken, "http://127.0.0.1:7777")
			resp.Body.Close()
			if resp.StatusCode != tc.status {
				t.Errorf("status = %d, want %d", resp.StatusCode, tc.status)
			}
		})
	}
}

func TestWriteTermBatchReportsExitedTerminal(t *testing.T) {
	ts, mgr, _ := newBatchTermServer(t, 2)
	batch := createBatch(t, ts, "a", "b")
	exiting, ok := mgr.Get(batch.Terminals[0].ID)
	if !ok {
		t.Fatal("terminal disappeared")
	}
	if _, err := exiting.Write([]byte("exit\n")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-exiting.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("terminal did not exit")
	}

	body, _ := json.Marshal(map[string]any{
		"terminalIds": []string{batch.Terminals[1].ID, batch.Terminals[0].ID},
		"data":        base64.StdEncoding.EncodeToString([]byte(":")),
	})
	resp := batchRequest(t, ts, http.MethodPost, "/api/term/batches/"+batch.ID+"/input", string(body), testToken, "http://127.0.0.1:7777")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var got struct {
		Results []term.BatchWriteResult `json:"results"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.Results[0].Status != term.BatchWriteExited || got.Results[1].Status != term.BatchWriteWritten {
		t.Fatalf("results = %#v", got.Results)
	}
}

func TestCloseTermBatchStopsOnlyBatchOwnedTerminals(t *testing.T) {
	ts, mgr, root := newBatchTermServer(t, 3)
	individual, err := mgr.Open(term.Spec{Project: "a", Dir: filepath.Join(root, "a"), Engine: term.EngineShell})
	if err != nil {
		t.Fatal(err)
	}
	batch := createBatch(t, ts, "a", "b")

	resp := batchRequest(t, ts, http.MethodDelete, "/api/term/batches/"+batch.ID, "", testToken, "http://127.0.0.1:7777")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var body struct {
		Results []term.BatchCloseResult `json:"results"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if len(body.Results) != 2 {
		t.Fatalf("results = %#v", body.Results)
	}
	if _, ok := mgr.Get(individual.ID()); !ok {
		t.Fatal("batch stop closed the individual terminal")
	}
	if _, ok := mgr.Batch(batch.ID); ok {
		t.Fatal("stopped batch remains registered")
	}
}

func waitForBatchOutput(t *testing.T, out <-chan []byte, want string) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	var got strings.Builder
	for {
		select {
		case chunk, ok := <-out:
			if !ok {
				t.Fatalf("terminal exited before %q; got %q", want, got.String())
			}
			got.Write(chunk)
			if strings.Contains(got.String(), want) {
				return
			}
		case <-deadline:
			t.Fatalf("terminal never printed %q; got %q", want, got.String())
		}
	}
}
