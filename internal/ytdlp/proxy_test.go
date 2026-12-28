package ytdlp

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/network"
)

func TestProxyPinsPublicAddressBeforeForwarding(t *testing.T) {
	seen := make(chan string, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.Method + " " + r.Host
		w.WriteHeader(http.StatusForbidden)
	}))
	defer upstream.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	local, err := startProxy(ctx, network.Options{Proxy: upstream.URL})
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
