package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadOrCreateTokenIsStableAndPrivate(t *testing.T) {
	p := filepath.Join(t.TempDir(), "token")
	a, err := LoadOrCreateToken(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(a) < 32 {
		t.Errorf("token is %d chars, want >= 32", len(a))
	}
	b, err := LoadOrCreateToken(p)
	if err != nil {
		t.Fatal(err)
	}
	if a != b {
		t.Error("a second call minted a new token; a reload would lock out the open tab")
	}
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("perm = %v, want 0600", fi.Mode().Perm())
	}
}

func TestCheckOrigin(t *testing.T) {
	tests := []struct {
		origin string
		want   bool
	}{
		{"http://127.0.0.1:7777", true},
		{"http://localhost:7777", true},
		{"", true}, // 非ブラウザのクライアント。トークンがあるなら利用者自身の curl
		{"http://127.0.0.1:1234", false},
		{"http://evil.example.com", false},
		{"https://localhost:7777", false},
		{"null", false},
	}
	for _, tt := range tests {
		if got := checkOrigin(tt.origin, 7777); got != tt.want {
			t.Errorf("checkOrigin(%q) = %v, want %v", tt.origin, got, tt.want)
		}
	}
}

func TestGuardTerm(t *testing.T) {
	const tok = "0123456789abcdef0123456789abcdef"
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	h := guardTerm(tok, 7777, ok)

	tests := []struct {
		name   string
		auth   string
		query  string
		origin string
		want   int
	}{
		{name: "bearer ok", auth: "Bearer " + tok, origin: "http://127.0.0.1:7777", want: 204},
		{name: "query ok", query: "?t=" + tok, origin: "http://localhost:7777", want: 204},
		{name: "no token", origin: "http://127.0.0.1:7777", want: 401},
		{name: "wrong token", auth: "Bearer nope", origin: "http://127.0.0.1:7777", want: 401},
		{name: "bad origin", auth: "Bearer " + tok, origin: "http://evil.example.com", want: 403},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/api/term"+tt.query, nil)
			if tt.auth != "" {
				r.Header.Set("Authorization", tt.auth)
			}
			if tt.origin != "" {
				r.Header.Set("Origin", tt.origin)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tt.want {
				t.Errorf("code = %d, want %d", w.Code, tt.want)
			}
		})
	}
}
