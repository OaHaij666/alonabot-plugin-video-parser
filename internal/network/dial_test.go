package network

import (
	"context"
	"errors"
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

func TestCanceledRequestHidesSignedURL(t *testing.T) {
	client, err := NewClient(Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	u := &url.URL{Scheme: "https", Host: "example.org", RawQuery: "signature=secret"}
	_, err = Get(ctx, client, u, nil)
	if !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "secret") {
		t.Fatalf("canceled request: %v", err)
	}
}
