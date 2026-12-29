package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"example.com/notes-core/backend/internal/database"
)

func TestPasswordAuthenticationProtectsAPIAndSupportsSessions(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "auth.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	static := fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte("<html>login shell</html>")},
	}
	handler, err := NewWithBlobDirAndAuth(db, static, filepath.Join(t.TempDir(), "blobs"), "correct horse battery staple")
	if err != nil {
		t.Fatalf("create authenticated handler: %v", err)
	}

	status := performRequest(handler, http.MethodGet, "http://example.com/api/auth/status", nil, nil)
	if status.Code != http.StatusOK || !bytes.Contains(status.Body.Bytes(), []byte(`"enabled":true`)) ||
		!bytes.Contains(status.Body.Bytes(), []byte(`"authenticated":false`)) {
		t.Fatalf("initial auth status = %d, %s", status.Code, status.Body.String())
	}

	health := performRequest(handler, http.MethodGet, "http://example.com/api/health", nil, nil)
	if health.Code != http.StatusOK {
		t.Fatalf("health should remain public, got %d", health.Code)
	}
	staticResponse := performRequest(handler, http.MethodGet, "http://example.com/", nil, nil)
	if staticResponse.Code != http.StatusOK {
		t.Fatalf("login shell should remain public, got %d", staticResponse.Code)
	}

	unauthorized := performRequest(handler, http.MethodGet, "http://example.com/api/tree", nil, nil)
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("protected API status = %d, want %d", unauthorized.Code, http.StatusUnauthorized)
	}

	wrongPassword, _ := json.Marshal(map[string]string{"password": "not the right password"})
	wrongLogin := performRequest(handler, http.MethodPost, "http://example.com/api/auth/login", wrongPassword, nil)
	if wrongLogin.Code != http.StatusUnauthorized {
		t.Fatalf("wrong password status = %d, want %d", wrongLogin.Code, http.StatusUnauthorized)
	}

	loginBody, _ := json.Marshal(map[string]string{"password": "correct horse battery staple"})
	login := performRequest(handler, http.MethodPost, "http://example.com/api/auth/login", loginBody, nil)
	if login.Code != http.StatusNoContent {
		t.Fatalf("login status = %d, body = %s", login.Code, login.Body.String())
	}
	cookies := login.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("login returned %d cookies, want one", len(cookies))
	}
	session := cookies[0]
	if session.Name != sessionCookieName || !session.HttpOnly || session.SameSite != http.SameSiteStrictMode || session.MaxAge <= 0 {
		t.Fatalf("session cookie attributes are not secure: %+v", session)
	}

	tree := performRequest(handler, http.MethodGet, "http://example.com/api/tree", nil, session)
	if tree.Code != http.StatusOK {
		t.Fatalf("authenticated tree status = %d, body = %s", tree.Code, tree.Body.String())
	}

	noteBody, _ := json.Marshal(map[string]any{
		"title": "Protected", "type": "text", "content": "private", "parentId": nil,
	})
	crossOriginResult := httptest.NewRecorder()
	crossOriginRequest := httptest.NewRequest(http.MethodPost, "http://example.com/api/notes", bytes.NewReader(noteBody))
	crossOriginRequest.AddCookie(session)
	crossOriginRequest.Header.Set("Content-Type", "application/json")
	crossOriginRequest.Header.Set("Origin", "https://attacker.example")
	handler.ServeHTTP(crossOriginResult, crossOriginRequest)
	if crossOriginResult.Code != http.StatusForbidden {
		t.Fatalf("cross-origin mutation status = %d, want %d", crossOriginResult.Code, http.StatusForbidden)
	}

	sameOriginRequest := httptest.NewRequest(http.MethodPost, "http://example.com/api/notes", bytes.NewReader(noteBody))
	sameOriginRequest.AddCookie(session)
	sameOriginRequest.Header.Set("Content-Type", "application/json")
	sameOriginRequest.Header.Set("Origin", "http://example.com")
	sameOriginResult := httptest.NewRecorder()
	handler.ServeHTTP(sameOriginResult, sameOriginRequest)
	if sameOriginResult.Code != http.StatusCreated {
		t.Fatalf("same-origin mutation status = %d, body = %s", sameOriginResult.Code, sameOriginResult.Body.String())
	}

	logoutRequest := httptest.NewRequest(http.MethodPost, "http://example.com/api/auth/logout", nil)
	logoutRequest.AddCookie(session)
	logoutRequest.Header.Set("Origin", "http://example.com")
	logout := httptest.NewRecorder()
	handler.ServeHTTP(logout, logoutRequest)
	if logout.Code != http.StatusNoContent {
		t.Fatalf("logout status = %d, body = %s", logout.Code, logout.Body.String())
	}

	afterLogout := httptest.NewRequest(http.MethodGet, "http://example.com/api/tree", nil)
	afterLogout.AddCookie(session)
	afterLogoutResponse := httptest.NewRecorder()
	handler.ServeHTTP(afterLogoutResponse, afterLogout)
	if afterLogoutResponse.Code != http.StatusUnauthorized {
		t.Fatalf("API after logout status = %d, want %d", afterLogoutResponse.Code, http.StatusUnauthorized)
	}
}

func TestAuthenticationRejectsWeakConfiguredPasswords(t *testing.T) {
	for _, password := range []string{"", "short", string(bytes.Repeat([]byte("x"), authPasswordMaxBytes+1))} {
		if password == "" {
			continue // Empty means explicitly disabled for local development.
		}
		if _, err := newAuthManager(password); err == nil {
			t.Fatalf("newAuthManager(%d bytes) accepted a weak or oversized password", len(password))
		}
	}
	if _, err := newAuthManager("long-enough-password"); err != nil {
		t.Fatalf("valid password rejected: %v", err)
	}
}

func TestLoginRateLimitResetsAfterWindow(t *testing.T) {
	auth := &authManager{loginAttempts: make(map[string]loginAttemptWindow)}
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	for attempt := 0; attempt < loginMaxAttempts; attempt++ {
		if !auth.allowLoginAttempt("192.0.2.10:1234", now) {
			t.Fatalf("attempt %d should be allowed", attempt+1)
		}
	}
	if auth.allowLoginAttempt("192.0.2.10:4321", now) {
		t.Fatal("attempt beyond configured limit should be rejected for the same client IP")
	}
	if !auth.allowLoginAttempt("192.0.2.10:4321", now.Add(loginWindow)) {
		t.Fatal("attempt should be allowed after the rate-limit window")
	}
}

func TestLoginRateLimitPrunesExpiredEntriesAndBoundsMemory(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	auth := &authManager{loginAttempts: map[string]loginAttemptWindow{
		"198.51.100.1": {started: now.Add(-2 * loginWindow), attempts: 1},
	}}
	if !auth.allowLoginAttempt("203.0.113.7", now) {
		t.Fatal("new client should be allowed")
	}
	if _, exists := auth.loginAttempts["198.51.100.1"]; exists {
		t.Fatal("expired rate-limit entry should be pruned")
	}

	full := &authManager{loginAttempts: make(map[string]loginAttemptWindow, loginMaxTrackedClients)}
	for index := 0; index < loginMaxTrackedClients; index++ {
		full.loginAttempts[netip.AddrFrom4([4]byte{10, byte(index >> 16), byte(index >> 8), byte(index)}).String()] = loginAttemptWindow{
			started: now, attempts: 1,
		}
	}
	if full.allowLoginAttempt("203.0.113.8", now) {
		t.Fatal("new client should be rejected when the rate-limit table is full")
	}
}

func TestTrustedProxyClientIPAndHTTPSDetection(t *testing.T) {
	prefixes, err := parseTrustedProxies("")
	if err != nil {
		t.Fatalf("parse default trusted proxies: %v", err)
	}
	auth := &authManager{trustedProxies: prefixes}

	proxied := httptest.NewRequest(http.MethodPost, "http://notes.internal/api/auth/login", nil)
	proxied.RemoteAddr = "127.0.0.1:4321"
	proxied.Header.Set("X-Forwarded-For", "198.51.100.1, 203.0.113.9")
	proxied.Header.Set("X-Forwarded-Proto", "https")
	if got := auth.clientIP(proxied); got != "203.0.113.9" {
		t.Fatalf("client IP behind trusted proxy = %q, want 203.0.113.9", got)
	}
	if !auth.requestIsHTTPS(proxied) {
		t.Fatal("trusted proxy X-Forwarded-Proto=https should mark the request as HTTPS")
	}

	direct := httptest.NewRequest(http.MethodPost, "http://notes.internal/api/auth/login", nil)
	direct.RemoteAddr = "192.0.2.44:4321"
	direct.Header.Set("X-Forwarded-For", "203.0.113.9")
	direct.Header.Set("X-Forwarded-Proto", "https")
	if got := auth.clientIP(direct); got != "192.0.2.44" {
		t.Fatalf("direct client IP = %q, want 192.0.2.44", got)
	}
	if auth.requestIsHTTPS(direct) {
		t.Fatal("untrusted peer must not be allowed to set X-Forwarded-Proto")
	}

	custom, err := parseTrustedProxies("10.0.0.0/8, 2001:db8::1")
	if err != nil {
		t.Fatalf("parse explicit trusted proxies: %v", err)
	}
	auth.trustedProxies = custom
	proxied.RemoteAddr = "10.20.30.40:4321"
	if got := auth.clientIP(proxied); got != "203.0.113.9" {
		t.Fatalf("client IP behind configured proxy range = %q, want 203.0.113.9", got)
	}
	proxied.RemoteAddr = "127.0.0.1:4321"
	if got := auth.clientIP(proxied); got != "127.0.0.1" {
		t.Fatalf("loopback is not trusted when explicit list excludes it, got %q", got)
	}
}

func TestTrustedProxyForwardedHostForSameOriginRequests(t *testing.T) {
	prefixes, err := parseTrustedProxies("")
	if err != nil {
		t.Fatal(err)
	}
	auth := &authManager{trustedProxies: prefixes}

	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/api/notes", nil)
	request.RemoteAddr = "127.0.0.1:4321"
	request.Host = "127.0.0.1:8080"
	request.Header.Set("X-Forwarded-Host", "notes.example.com")
	request.Header.Set("Origin", "https://notes.example.com")
	if !auth.sameOriginRequest(request) {
		t.Fatal("trusted proxy forwarded host should match the browser origin")
	}
	request.Header.Set("X-Forwarded-Port", "8443")
	request.Header.Set("Origin", "https://notes.example.com:8443")
	if !auth.sameOriginRequest(request) {
		t.Fatal("trusted proxy forwarded host and port should match the browser origin")
	}
	request.Header.Set("Origin", "https://attacker.example")
	if auth.sameOriginRequest(request) {
		t.Fatal("cross-origin request must stay rejected")
	}

	request.RemoteAddr = "192.0.2.44:4321"
	request.Header.Set("Origin", "https://notes.example.com")
	if auth.sameOriginRequest(request) {
		t.Fatal("untrusted peer must not be allowed to spoof X-Forwarded-Host")
	}
}

func TestParseTrustedProxiesRejectsInvalidEntries(t *testing.T) {
	for _, value := range []string{"not-an-ip", "10.0.0.0/99", "10.0.0.1, "} {
		if _, err := parseTrustedProxies(value); err == nil {
			t.Fatalf("parseTrustedProxies(%q) accepted invalid input", value)
		}
	}
}

func performRequest(handler http.Handler, method, target string, body []byte, cookie *http.Cookie) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, target, bytes.NewReader(body))
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if cookie != nil {
		request.AddCookie(cookie)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}
