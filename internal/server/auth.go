package server

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// LoadOrCreateToken returns the terminal API token, minting it on first use.
//
// It must survive a restart: the token lives in the open tab's sessionStorage,
// and a fresh token on every start would silently break every terminal in a tab
// the user did not reload.
func LoadOrCreateToken(path string) (string, error) {
	if b, err := os.ReadFile(path); err == nil {
		if tok := strings.TrimSpace(string(b)); len(tok) >= 32 {
			return tok, nil
		}
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	tok := hex.EncodeToString(b)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if err := os.Chmod(path, 0o600); err != nil { // umask に依存しない
		return "", err
	}
	if _, err := f.WriteString(tok); err != nil {
		return "", err
	}
	return tok, nil
}

// checkOrigin validates the browser's Origin against our own.
//
// This is the load-bearing check of the terminal layer. WebSocket upgrades are
// exempt from the same-origin policy: any page on any site can open a socket to
// 127.0.0.1 and the browser will not stop it. Without this, a page the user
// merely visited could drive their shell.
//
// An absent Origin is allowed: that request did not come from a browser, and a
// non-browser client that already holds the token is the user's own curl.
func checkOrigin(origin string, port int) bool {
	if origin == "" {
		return true
	}
	return origin == fmt.Sprintf("http://127.0.0.1:%d", port) ||
		origin == fmt.Sprintf("http://localhost:%d", port)
}

// tokenFrom pulls the token from the Authorization header, falling back to the
// query. The browser's WebSocket API cannot set headers, so ws:// carries it in
// ?t=. projstat keeps no request log, so the query never lands anywhere.
func tokenFrom(r *http.Request) string {
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		return strings.TrimPrefix(h, "Bearer ")
	}
	return r.URL.Query().Get("t")
}

// guardTerm protects the terminal endpoints — and only those. The read-only API
// stays open: the threat we are defending against is losing the shell, not
// losing the project list.
func guardTerm(token string, port int, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !checkOrigin(r.Header.Get("Origin"), port) {
			http.Error(w, "forbidden origin", http.StatusForbidden)
			return
		}
		got := tokenFrom(r)
		if subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}
