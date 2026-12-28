package network

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"
)

func TestResolverSelection(t *testing.T) {
	for _, name := range []string{"", "system"} {
		if r, err := newResolver(name, nil); err != nil || r != net.DefaultResolver {
			t.Fatalf("%q did not use system DNS: %v", name, err)
		}
	}
	if _, err := NewTransport(Options{DNS: "unknown"}); err == nil {
		t.Fatal("unexpected fallback to system DNS")
	}
	for provider, address := range map[string]string{"google": "8.8.8.8:853", "cloudflare": "1.1.1.1:853"} {
		t.Run(provider, func(t *testing.T) {
			blocked := errors.New("proxy refused DNS")
			r, err := newResolver(provider, func(ctx context.Context, network, target string) (net.Conn, error) {
				if network != "tcp" || target != address {
					t.Fatalf("unexpected DNS route %s %s", network, target)
				}
				return nil, blocked
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := r.Dial(t.Context(), "udp", "127.0.0.1:53"); !errors.Is(err, blocked) {
				t.Fatalf("lost DNS failure: %v", err)
			}
		})
	}
}

func TestDNSHandshakeStopsWithCaller(t *testing.T) {
	for _, want := range []error{context.Canceled, context.DeadlineExceeded} {
		t.Run(want.Error(), func(t *testing.T) {
			client, peer := net.Pipe()
			defer peer.Close()
			r, err := newResolver("google", func(context.Context, string, string) (net.Conn, error) { return client, nil })
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
			defer cancel()
			if want == context.Canceled {
				cancel()
			}
			if _, err := r.Dial(ctx, "tcp", ""); !errors.Is(err, want) {
				t.Fatalf("handshake: %v, want %v", err, want)
			}
		})
	}
}

func TestEncryptedDNSDoesNotExpandMediaDestinations(t *testing.T) {
	tr, err := NewTransport(Options{DNS: "cloudflare"})
	if err != nil {
		t.Fatal(err)
	}
	defer tr.CloseIdleConnections()
	for _, target := range []string{"127.0.0.1:443", "1.1.1.1:853", "[::1]:80"} {
		if c, err := tr.DialContext(t.Context(), "tcp", target); err == nil {
			c.Close()
			t.Errorf("accepted %s", target)
		}
	}
}
