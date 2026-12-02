package safehttp

import (
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDNSOverHTTPSValidatesReturnedAddresses(t *testing.T) {
	endpoint, err := url.Parse("https://dns.example.org/resolve")
	if err != nil {
		t.Fatal(err)
	}
	const goodAnswer = `{"type":1,"TTL":120,"data":"1.1.1.1"}`
	for _, tc := range []struct {
		name, answers string
		wantError     bool
	}{
		{"public", goodAnswer, false},
		{"mixed public and private", goodAnswer + `,{"type":1,"TTL":120,"data":"10.0.0.1"}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.Query().Get("name") != "video.example.org" || r.URL.Query().Get("type") != "1" {
					t.Fatalf("unexpected DNS query: %v", r.URL.Query())
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"Status":0,"Answer":[` + tc.answers + `]}`))}, nil
			})}
			ips, ttl, err := lookupDNS(t.Context(), client, endpoint, "video.example.org", 1)
			if tc.wantError {
				if err == nil || len(ips) > 0 {
					t.Fatalf("accepted forbidden DNS answer %v", ips)
				}
				return
			}
			if err != nil || len(ips) != 1 || ips[0] != netip.MustParseAddr("1.1.1.1") || ttl != 120*time.Second {
				t.Fatalf("lookupDNS = %v, %v, %v", ips, ttl, err)
			}
		})
	}
}
