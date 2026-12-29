package httpapi

import (
	"net/netip"
	"net/url"
	"testing"
)

func TestPublicIPRejectsReservedAndPrivateRanges(t *testing.T) {
	blocked := []string{
		"0.0.0.0", "0.0.0.1", "10.0.0.1", "100.64.0.1", "127.0.0.1",
		"169.254.1.1", "172.16.0.1", "192.0.0.1", "192.0.2.1",
		"192.88.99.1", "192.168.1.1", "198.18.0.1", "198.51.100.1",
		"203.0.113.1", "224.0.0.1", "240.0.0.1", "255.255.255.255",
		"::", "::1", "::ffff:127.0.0.1", "::ffff:10.0.0.1",
		"64:ff9b::1", "64:ff9b:1::1", "100::1", "2001::1", "2001:2::1",
		"2001:10::1", "2001:20::1", "2001:db8::1", "2002::1",
		"fc00::1", "fd12:3456::1", "fe80::1", "ff02::1",
	}
	for _, value := range blocked {
		if publicIP(netip.MustParseAddr(value)) {
			t.Errorf("publicIP(%s) = true, want false", value)
		}
	}

	allowed := []string{
		"1.1.1.1", "8.8.8.8", "93.184.216.34",
		"2606:4700:4700::1111", "2001:4860:4860::8888",
	}
	for _, value := range allowed {
		if !publicIP(netip.MustParseAddr(value)) {
			t.Errorf("publicIP(%s) = false, want true", value)
		}
	}
}

func TestValidCaptureURL(t *testing.T) {
	allowed := []string{
		"https://example.com/article",
		"http://example.com:80/path",
		"https://example.com:443/path?q=1",
	}
	for _, raw := range allowed {
		parsed, err := url.Parse(raw)
		if err != nil || !validCaptureURL(parsed) {
			t.Errorf("validCaptureURL(%q) = false (err=%v), want true", raw, err)
		}
	}
	blocked := []string{
		"ftp://example.com/file",
		"https://user:pass@example.com/",
		"http://example.com:8080/",
		"https://example.com:8443/",
		"http:///missing-host",
	}
	for _, raw := range blocked {
		parsed, err := url.Parse(raw)
		if err == nil && validCaptureURL(parsed) {
			t.Errorf("validCaptureURL(%q) = true, want false", raw)
		}
	}
}
