package safehttp

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
)

func TestPublicDestinations(t *testing.T) {
	for _, raw := range []string{"127.0.0.1", "::1", "::ffff:10.0.0.1", "100.64.0.1", "169.254.169.254", "192.168.1.2", "198.18.0.1", "fd00::1", "64:ff9b::c0a8:0101"} {
		if publicIP(netip.MustParseAddr(raw)) {
			t.Errorf("allowed non-public address %s", raw)
		}
	}
	for _, raw := range []string{"1.1.1.1", "2001:4860:4860::8888"} {
		if !publicIP(netip.MustParseAddr(raw)) {
			t.Errorf("rejected public address %s", raw)
		}
	}
	for _, raw := range []string{"file:///tmp/clip.mp4", "https://user@1.1.1.1/", "http://1.1.1.1:443/", "https://[::ffff:127.0.0.1]/"} {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if CheckURL(u) == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}

func TestProxyPinsPublicAddressBeforeForwarding(t *testing.T) {
	seen := make(chan string, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.Method + " " + r.Host
		w.WriteHeader(http.StatusForbidden)
	}))
	defer upstream.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	local, err := Proxy(ctx, upstream.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	proxy, err := url.Parse(local)
	if err != nil {
		t.Fatal(err)
	}
	transport := &http.Transport{Proxy: http.ProxyURL(proxy)}
	defer transport.CloseIdleConnections()
	for _, requestURL := range []string{"https://127.0.0.1/", "https://1.1.1.1/"} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := transport.RoundTrip(req)
		if err == nil {
			resp.Body.Close()
			t.Fatalf("unexpected tunnel success for %s", requestURL)
		}
	}
	select {
	case got := <-seen:
		if got != "CONNECT "+net.JoinHostPort("1.1.1.1", "443") {
			t.Fatalf("upstream saw %q", got)
		}
	default:
		t.Fatal("upstream did not see the public request")
	}
}

func TestCopyLimitDoesNotWriteExtraBytes(t *testing.T) {
	var output bytes.Buffer
	if err := Copy(&output, strings.NewReader("abcd"), 3); !errors.Is(err, ErrTooLarge) || output.String() != "abc" {
		t.Fatalf("oversized copy wrote %q, returned %v", output.String(), err)
	}
	if err := Copy(io.Discard, strings.NewReader("abc"), 3); err != nil {
		t.Fatalf("exact limit copy failed: %v", err)
	}
}
