package httpapi

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	authPasswordMinBytes      = 12
	authPasswordMaxBytes      = 1024
	passwordHashRounds        = 600_000
	sessionCookieName         = "notes_core_session"
	sessionLifetime           = 12 * time.Hour
	loginWindow               = 15 * time.Minute
	loginMaxAttempts          = 5
	loginMaxTrackedClients    = 10_000
	loginAttemptPruneInterval = time.Minute
)

type authManager struct {
	passwordSalt   []byte
	passwordHash   []byte
	trustedProxies []netip.Prefix

	mu             sync.Mutex
	sessions       map[[32]byte]time.Time
	loginAttempts  map[string]loginAttemptWindow
	nextLoginPrune time.Time
}

type loginAttemptWindow struct {
	started  time.Time
	attempts int
}

var defaultTrustedProxyPrefixes = mustParsePrefixes("127.0.0.0/8", "::1/128")

func mustParsePrefixes(values ...string) []netip.Prefix {
	prefixes := make([]netip.Prefix, 0, len(values))
	for _, value := range values {
		prefixes = append(prefixes, netip.MustParsePrefix(value))
	}
	return prefixes
}

// parseTrustedProxies accepts a comma-separated list of IPs or CIDR ranges.
// An empty value trusts loopback peers only, which covers the recommended
// local reverse-proxy deployment.
func parseTrustedProxies(spec string) ([]netip.Prefix, error) {
	if strings.TrimSpace(spec) == "" {
		return append([]netip.Prefix(nil), defaultTrustedProxyPrefixes...), nil
	}
	entries := strings.Split(spec, ",")
	prefixes := make([]netip.Prefix, 0, len(entries))
	for _, entry := range entries {
		value := strings.TrimSpace(entry)
		if value == "" {
			return nil, errors.New("trusted proxy list contains an empty entry")
		}
		if strings.Contains(value, "/") {
			prefix, err := netip.ParsePrefix(value)
			if err != nil {
				return nil, fmt.Errorf("invalid trusted proxy %q: %w", value, err)
			}
			prefixes = append(prefixes, prefix.Masked())
			continue
		}
		addr, err := netip.ParseAddr(value)
		if err != nil {
			return nil, fmt.Errorf("invalid trusted proxy %q: %w", value, err)
		}
		addr = addr.Unmap()
		prefixes = append(prefixes, netip.PrefixFrom(addr, addr.BitLen()))
	}
	return prefixes, nil
}

func newAuthManager(password string) (*authManager, error) {
	return newAuthManagerWithProxies(password, defaultTrustedProxyPrefixes)
}

func newAuthManagerWithProxies(password string, trustedProxies []netip.Prefix) (*authManager, error) {
	passwordBytes := []byte(password)
	if len(passwordBytes) < authPasswordMinBytes || len(passwordBytes) > authPasswordMaxBytes {
		return nil, fmt.Errorf("NOTES_AUTH_PASSWORD must contain between %d and %d bytes", authPasswordMinBytes, authPasswordMaxBytes)
	}

	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, fmt.Errorf("generate password salt: %w", err)
	}

	return &authManager{
		passwordSalt:   salt,
		passwordHash:   derivePasswordKey(passwordBytes, salt),
		trustedProxies: append([]netip.Prefix(nil), trustedProxies...),
		sessions:       make(map[[32]byte]time.Time),
		loginAttempts:  make(map[string]loginAttemptWindow),
	}, nil
}

// derivePasswordKey implements PBKDF2-HMAC-SHA256 for one 32-byte block.
// The salt is generated once at startup and the derived key is kept in memory.
func derivePasswordKey(password, salt []byte) []byte {
	mac := hmac.New(sha256.New, password)
	var blockIndex [4]byte
	binary.BigEndian.PutUint32(blockIndex[:], 1)
	_, _ = mac.Write(salt)
	_, _ = mac.Write(blockIndex[:])

	u := mac.Sum(nil)
	derived := append([]byte(nil), u...)
	for round := 1; round < passwordHashRounds; round++ {
		mac.Reset()
		_, _ = mac.Write(u)
		u = mac.Sum(nil)
		for i := range derived {
			derived[i] ^= u[i]
		}
	}
	return derived
}

func (a *authManager) verifyPassword(password string) bool {
	if len(password) > authPasswordMaxBytes {
		return false
	}
	candidate := derivePasswordKey([]byte(password), a.passwordSalt)
	return subtle.ConstantTimeCompare(candidate, a.passwordHash) == 1
}

func (a *authManager) allowLoginAttempt(clientKey string, now time.Time) bool {
	key := loginClientKey(clientKey)

	a.mu.Lock()
	defer a.mu.Unlock()

	if a.loginAttempts == nil {
		a.loginAttempts = make(map[string]loginAttemptWindow)
	}
	if a.nextLoginPrune.IsZero() || !now.Before(a.nextLoginPrune) {
		for candidate, window := range a.loginAttempts {
			if !now.Before(window.started.Add(loginWindow)) {
				delete(a.loginAttempts, candidate)
			}
		}
		a.nextLoginPrune = now.Add(loginAttemptPruneInterval)
	}

	window, exists := a.loginAttempts[key]
	if !exists || !now.Before(window.started.Add(loginWindow)) {
		if !exists && len(a.loginAttempts) >= loginMaxTrackedClients {
			return false
		}
		window = loginAttemptWindow{started: now}
	}
	if window.attempts >= loginMaxAttempts {
		a.loginAttempts[key] = window
		return false
	}
	window.attempts++
	a.loginAttempts[key] = window
	return true
}

func (a *authManager) resetLoginAttempts(clientKey string) {
	a.mu.Lock()
	delete(a.loginAttempts, loginClientKey(clientKey))
	a.mu.Unlock()
}

func loginClientKey(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err == nil && host != "" {
		return host
	}
	if strings.TrimSpace(remoteAddr) == "" {
		return "unknown"
	}
	return remoteAddr
}

func remoteAddrIP(remoteAddr string) (netip.Addr, bool) {
	host := remoteAddr
	if parsedHost, _, err := net.SplitHostPort(remoteAddr); err == nil && parsedHost != "" {
		host = parsedHost
	}
	host = strings.Trim(host, "[]")
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}

func isTrustedProxy(addr netip.Addr, prefixes []netip.Prefix) bool {
	if !addr.IsValid() {
		return false
	}
	for _, prefix := range prefixes {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

func peerIsTrustedProxy(r *http.Request, prefixes []netip.Prefix) bool {
	addr, ok := remoteAddrIP(r.RemoteAddr)
	return ok && isTrustedProxy(addr, prefixes)
}

// clientIP resolves the requesting client address. Forwarding headers are only
// honored when the immediate peer is a configured trusted proxy; in that case
// the rightmost untrusted address in X-Forwarded-For is used.
func (a *authManager) clientIP(r *http.Request) string {
	peerKey := loginClientKey(r.RemoteAddr)
	addr, ok := remoteAddrIP(r.RemoteAddr)
	if !ok || !isTrustedProxy(addr, a.trustedProxies) {
		return peerKey
	}
	values := r.Header.Values("X-Forwarded-For")
	if len(values) == 0 {
		return peerKey
	}
	chain := make([]string, 0)
	for _, value := range values {
		chain = append(chain, strings.Split(value, ",")...)
	}
	for index := len(chain) - 1; index >= 0; index-- {
		candidate := strings.TrimSpace(chain[index])
		if candidate == "" {
			continue
		}
		if host, _, err := net.SplitHostPort(candidate); err == nil && host != "" {
			candidate = host
		}
		ip, err := netip.ParseAddr(strings.Trim(candidate, "[]"))
		if err != nil {
			continue
		}
		ip = ip.Unmap()
		if !isTrustedProxy(ip, a.trustedProxies) {
			return ip.String()
		}
	}
	return peerKey
}

func (a *authManager) requestIsHTTPS(r *http.Request) bool {
	return requestIsHTTPS(r, a.trustedProxies)
}

func requestIsHTTPS(r *http.Request, trustedProxies []netip.Prefix) bool {
	if r.TLS != nil {
		return true
	}
	if !peerIsTrustedProxy(r, trustedProxies) {
		return false
	}
	for _, value := range strings.Split(r.Header.Get("X-Forwarded-Proto"), ",") {
		proto := strings.TrimSpace(value)
		if proto == "" {
			continue
		}
		return strings.EqualFold(proto, "https")
	}
	return false
}

func (a *authManager) requestHosts(r *http.Request) []string {
	hosts := make([]string, 0, 3)
	if r.Host != "" {
		hosts = append(hosts, r.Host)
	}
	if !peerIsTrustedProxy(r, a.trustedProxies) {
		return hosts
	}
	forwardedPort := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Port"), ",")[0])
	for _, value := range r.Header.Values("X-Forwarded-Host") {
		for _, raw := range strings.Split(value, ",") {
			host := strings.TrimSpace(raw)
			if host == "" {
				continue
			}
			hosts = append(hosts, host)
			if forwardedPort == "" || hostIncludesPort(host) {
				continue
			}
			hosts = append(hosts, net.JoinHostPort(strings.Trim(host, "[]"), forwardedPort))
		}
	}
	return hosts
}

func hostIncludesPort(host string) bool {
	_, _, err := net.SplitHostPort(host)
	return err == nil
}

func (a *authManager) createSession(w http.ResponseWriter, r *http.Request) error {
	rawToken := make([]byte, 32)
	if _, err := rand.Read(rawToken); err != nil {
		return fmt.Errorf("generate session token: %w", err)
	}
	tokenHash := sha256.Sum256(rawToken)
	now := time.Now()

	a.mu.Lock()
	for key, expiresAt := range a.sessions {
		if !now.Before(expiresAt) {
			delete(a.sessions, key)
		}
	}
	a.sessions[tokenHash] = now.Add(sessionLifetime)
	a.mu.Unlock()

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    base64.RawURLEncoding.EncodeToString(rawToken),
		Path:     "/",
		HttpOnly: true,
		Secure:   a.requestIsHTTPS(r),
		SameSite: http.SameSiteStrictMode,
		Expires:  now.Add(sessionLifetime),
		MaxAge:   int(sessionLifetime.Seconds()),
	})
	return nil
}

func (a *authManager) authenticated(r *http.Request) bool {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		return false
	}
	rawToken, err := base64.RawURLEncoding.DecodeString(cookie.Value)
	if err != nil || len(rawToken) != 32 {
		return false
	}

	tokenHash := sha256.Sum256(rawToken)
	now := time.Now()

	a.mu.Lock()
	expiresAt, exists := a.sessions[tokenHash]
	if exists && !now.Before(expiresAt) {
		delete(a.sessions, tokenHash)
		exists = false
	}
	a.mu.Unlock()

	return exists
}

func (a *authManager) revokeSession(r *http.Request) {
	cookie, err := r.Cookie(sessionCookieName)
	if err == nil {
		if rawToken, decodeErr := base64.RawURLEncoding.DecodeString(cookie.Value); decodeErr == nil && len(rawToken) == 32 {
			tokenHash := sha256.Sum256(rawToken)
			a.mu.Lock()
			delete(a.sessions, tokenHash)
			a.mu.Unlock()
		}
	}
}

func (a *authManager) refreshSession(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		return
	}
	rawToken, err := base64.RawURLEncoding.DecodeString(cookie.Value)
	if err != nil || len(rawToken) != 32 {
		return
	}
	tokenHash := sha256.Sum256(rawToken)
	now := time.Now()

	a.mu.Lock()
	expiresAt, exists := a.sessions[tokenHash]
	if exists && now.Before(expiresAt) {
		a.sessions[tokenHash] = now.Add(sessionLifetime)
	} else {
		if exists {
			delete(a.sessions, tokenHash)
		}
		exists = false
	}
	a.mu.Unlock()
	if !exists {
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    cookie.Value,
		Path:     "/",
		HttpOnly: true,
		Secure:   a.requestIsHTTPS(r),
		SameSite: http.SameSiteStrictMode,
		Expires:  now.Add(sessionLifetime),
		MaxAge:   int(sessionLifetime.Seconds()),
	})
}

func (a *authManager) clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   a.requestIsHTTPS(r),
		SameSite: http.SameSiteStrictMode,
		Expires:  time.Unix(1, 0),
		MaxAge:   -1,
	})
}

func (a *authManager) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") ||
			r.URL.Path == "/api/health" ||
			r.URL.Path == "/api/auth/status" ||
			r.URL.Path == "/api/auth/login" {
			next.ServeHTTP(w, r)
			return
		}

		w.Header().Set("Cache-Control", "no-store")
		if !a.authenticated(r) {
			writeError(w, http.StatusUnauthorized, "unauthorized", "Authentication required")
			return
		}
		if !isSafeHTTPMethod(r.Method) && !a.sameOriginRequest(r) {
			writeError(w, http.StatusForbidden, "csrf_rejected", "Request origin is not allowed")
			return
		}
		a.refreshSession(w, r)
		next.ServeHTTP(w, r)
	})
}

func isSafeHTTPMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	default:
		return false
	}
}

func (a *authManager) sameOriginRequest(r *http.Request) bool {
	if strings.EqualFold(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")), "cross-site") {
		return false
	}

	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		origin = strings.TrimSpace(r.Header.Get("Referer"))
	}
	if origin == "" {
		return true
	}

	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" {
		return false
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return false
	}
	for _, host := range a.requestHosts(r) {
		if strings.EqualFold(parsed.Host, host) {
			return true
		}
	}
	return false
}

func (s *Server) authStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	enabled := s.auth != nil
	writeJSON(w, http.StatusOK, map[string]bool{
		"enabled":       enabled,
		"authenticated": !enabled || s.auth.authenticated(r),
	})
}

func (s *Server) authLogin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if s.auth == nil {
		writeError(w, http.StatusNotFound, "auth_disabled", "Authentication is not enabled")
		return
	}

	clientIP := s.auth.clientIP(r)
	if !s.auth.allowLoginAttempt(clientIP, time.Now()) {
		w.Header().Set("Retry-After", strconv.Itoa(int(loginWindow.Seconds())))
		writeError(w, http.StatusTooManyRequests, "login_rate_limited", "Too many login attempts; try again in 15 minutes")
		return
	}

	var input struct {
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if !s.auth.verifyPassword(input.Password) {
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "Invalid password")
		return
	}

	s.auth.resetLoginAttempts(clientIP)
	if err := s.auth.createSession(w, r); err != nil {
		writeError(w, http.StatusInternalServerError, "session_creation_failed", "Could not create an authenticated session")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) authLogout(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if s.auth == nil {
		writeError(w, http.StatusNotFound, "auth_disabled", "Authentication is not enabled")
		return
	}
	s.auth.revokeSession(r)
	s.auth.clearSessionCookie(w, r)
	w.WriteHeader(http.StatusNoContent)
}
