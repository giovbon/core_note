package httpapi

import (
	"context"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"example.com/notes-core/backend/internal/database"
)

func TestFrontendCacheHeadersAndMissingAssetFallback(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "server.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	static := fstest.MapFS{
		"index.html":                     &fstest.MapFile{Data: []byte("<html>shell</html>")},
		"assets/app-abc123.js":           &fstest.MapFile{Data: []byte("console.log(1);")},
		"excalidraw/fonts/fixture.woff2": &fstest.MapFile{Data: []byte("font")},
	}
	handler := NewWithBlobDir(db, static, filepath.Join(t.TempDir(), "blobs"))
	defer func() {
		if err := handler.Close(context.Background()); err != nil {
			t.Errorf("close handler: %v", err)
		}
	}()

	asset := performRequest(handler, http.MethodGet, "http://example.com/assets/app-abc123.js", nil, nil)
	if asset.Code != http.StatusOK || asset.Body.String() != "console.log(1);" {
		t.Fatalf("asset response = %d %q", asset.Code, asset.Body.String())
	}
	if cache := asset.Header().Get("Cache-Control"); !strings.Contains(cache, "immutable") {
		t.Fatalf("asset Cache-Control = %q, want immutable", cache)
	}
	if contentType := asset.Header().Get("Content-Type"); !strings.HasPrefix(contentType, "text/javascript") {
		t.Fatalf("asset Content-Type = %q, want text/javascript", contentType)
	}

	missing := performRequest(handler, http.MethodGet, "http://example.com/assets/missing.js", nil, nil)
	if missing.Code != http.StatusNotFound || !strings.Contains(missing.Body.String(), "asset_not_found") {
		t.Fatalf("missing asset response = %d %s, want 404 asset_not_found", missing.Code, missing.Body.String())
	}

	route := performRequest(handler, http.MethodGet, "http://example.com/notes/123", nil, nil)
	if route.Code != http.StatusOK || !strings.Contains(route.Body.String(), "shell") {
		t.Fatalf("SPA route response = %d %q", route.Code, route.Body.String())
	}
	if cache := route.Header().Get("Cache-Control"); cache != "no-cache" {
		t.Fatalf("SPA route Cache-Control = %q, want no-cache", cache)
	}

	font := performRequest(handler, http.MethodGet, "http://example.com/excalidraw/fonts/fixture.woff2", nil, nil)
	if font.Code != http.StatusOK || font.Body.String() != "font" {
		t.Fatalf("font response = %d %q", font.Code, font.Body.String())
	}
	if contentType := font.Header().Get("Content-Type"); contentType != "font/woff2" {
		t.Fatalf("font Content-Type = %q, want font/woff2", contentType)
	}
	if cache := font.Header().Get("Cache-Control"); cache != "no-cache" {
		t.Fatalf("font Cache-Control = %q, want no-cache", cache)
	}
}

func TestSecurityHeadersIncludeCSPAndConditionalHSTS(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "security.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	static := fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte("<html>shell</html>")},
	}
	handler := NewWithBlobDir(db, static, filepath.Join(t.TempDir(), "blobs"))
	defer func() {
		if err := handler.Close(context.Background()); err != nil {
			t.Errorf("close handler: %v", err)
		}
	}()

	serve := func(request *http.Request) *httptest.ResponseRecorder {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}

	plain := serve(httptest.NewRequest(http.MethodGet, "http://example.com/", nil))
	if plain.Code != http.StatusOK {
		t.Fatalf("plain request status = %d", plain.Code)
	}
	csp := plain.Header().Get("Content-Security-Policy")
	for _, directive := range []string{
		"default-src 'self'",
		"script-src 'self' 'wasm-unsafe-eval' https://www.youtube.com",
		"style-src 'self' 'unsafe-inline'",
		"img-src 'self' data: blob:",
		"object-src 'none'",
		"base-uri 'none'",
		"frame-src 'self' blob: https://www.youtube-nocookie.com",
		"frame-ancestors 'self'",
	} {
		if !strings.Contains(csp, directive) {
			t.Fatalf("Content-Security-Policy %q is missing %q", csp, directive)
		}
	}
	if got := plain.Header().Get("Strict-Transport-Security"); got != "" {
		t.Fatalf("plain HTTP response sent HSTS %q", got)
	}

	apiResponse := serve(httptest.NewRequest(http.MethodGet, "http://example.com/api/health", nil))
	if apiResponse.Code != http.StatusOK {
		t.Fatalf("health status = %d", apiResponse.Code)
	}
	if apiResponse.Header().Get("Content-Security-Policy") == "" {
		t.Fatal("API response is missing Content-Security-Policy")
	}

	directTLS := httptest.NewRequest(http.MethodGet, "https://example.com/", nil)
	directTLS.TLS = &tls.ConnectionState{}
	if got := serve(directTLS).Header().Get("Strict-Transport-Security"); got != "max-age=31536000" {
		t.Fatalf("direct TLS HSTS = %q, want max-age=31536000", got)
	}

	trustedProxy := httptest.NewRequest(http.MethodGet, "http://example.com/", nil)
	trustedProxy.RemoteAddr = "127.0.0.1:4321"
	trustedProxy.Header.Set("X-Forwarded-Proto", "https")
	if got := serve(trustedProxy).Header().Get("Strict-Transport-Security"); got != "max-age=31536000" {
		t.Fatalf("trusted proxy HSTS = %q, want max-age=31536000", got)
	}

	untrustedProxy := httptest.NewRequest(http.MethodGet, "http://example.com/", nil)
	untrustedProxy.RemoteAddr = "192.0.2.10:4321"
	untrustedProxy.Header.Set("X-Forwarded-Proto", "https")
	if got := serve(untrustedProxy).Header().Get("Strict-Transport-Security"); got != "" {
		t.Fatalf("untrusted proxy spoofed HSTS %q", got)
	}

	customHandler, err := NewWithOptions(db, static, filepath.Join(t.TempDir(), "custom-blobs"), "", ServerOptions{TrustedProxies: "10.0.0.0/8"})
	if err != nil {
		t.Fatalf("create handler with custom trusted proxies: %v", err)
	}
	defer func() {
		if err := customHandler.Close(context.Background()); err != nil {
			t.Errorf("close custom handler: %v", err)
		}
	}()
	customProxy := httptest.NewRequest(http.MethodGet, "http://example.com/", nil)
	customProxy.RemoteAddr = "10.20.30.40:4321"
	customProxy.Header.Set("X-Forwarded-Proto", "https")
	customResponse := httptest.NewRecorder()
	customHandler.ServeHTTP(customResponse, customProxy)
	if got := customResponse.Header().Get("Strict-Transport-Security"); got != "max-age=31536000" {
		t.Fatalf("custom trusted proxy HSTS = %q, want max-age=31536000", got)
	}

	loopbackNotTrusted := httptest.NewRequest(http.MethodGet, "http://example.com/", nil)
	loopbackNotTrusted.RemoteAddr = "127.0.0.1:4321"
	loopbackNotTrusted.Header.Set("X-Forwarded-Proto", "https")
	loopbackResponse := httptest.NewRecorder()
	customHandler.ServeHTTP(loopbackResponse, loopbackNotTrusted)
	if got := loopbackResponse.Header().Get("Strict-Transport-Security"); got != "" {
		t.Fatalf("explicit trusted-proxy list still trusted loopback: HSTS %q", got)
	}
}
