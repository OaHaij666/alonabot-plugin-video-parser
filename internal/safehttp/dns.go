package safehttp

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"sync"
	"time"
)

type lookupIP func(context.Context, string) ([]netip.Addr, error)

func systemLookup(ctx context.Context, host string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

// jsonDNS uses a DNS-over-HTTPS JSON endpoint. The endpoint itself is reached
// through the system resolver and the same public-address dial guard.
func jsonDNS(raw string, dial dialFunc) (lookupIP, error) {
	if raw == "" {
		return systemLookup, nil
	}
	endpoint, err := url.Parse(raw)
	if err != nil || endpoint.Scheme != "https" || CheckURL(endpoint) != nil || endpoint.Fragment != "" || endpoint.RawQuery != "" {
		return nil, errors.New("invalid DNS-over-HTTPS URL")
	}
	upstream := client(guardDial(dial, systemLookup))
	upstream.Timeout = dnsTimeout
	upstream.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	type cached struct {
		ips   []netip.Addr
		until time.Time
	}
	var mu sync.Mutex
	cache := make(map[string]cached)
	return func(ctx context.Context, host string) ([]netip.Addr, error) {
		mu.Lock()
		entry := cache[host]
		mu.Unlock()
		if time.Now().Before(entry.until) {
			return entry.ips, nil
		}
		ips, ttl, err := lookupDNS(ctx, upstream, endpoint, host, dnsA)
		if err != nil || len(ips) == 0 {
			ips, ttl, err = lookupDNS(ctx, upstream, endpoint, host, dnsAAAA)
		}
		if err != nil || len(ips) == 0 {
			return nil, errors.New("DNS-over-HTTPS lookup failed")
		}
		if ttl > 0 {
			mu.Lock()
			if len(cache) >= maxDNSHosts {
				clear(cache)
			}
			cache[host] = cached{ips: ips, until: time.Now().Add(ttl)}
			mu.Unlock()
		}
		return ips, nil
	}, nil
}

func lookupDNS(ctx context.Context, upstream *http.Client, endpoint *url.URL, host string, kind int) ([]netip.Addr, time.Duration, error) {
	u := *endpoint
	u.RawQuery = url.Values{"name": {host}, "type": {strconv.Itoa(kind)}}.Encode()
	resp, err := Get(ctx, upstream, &u, http.Header{"Accept": {"application/dns-json"}})
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	var payload limitedBytes
	if err := Copy(&payload, resp.Body, maxDNSResponse); err != nil {
		return nil, 0, err
	}
	var doc struct {
		Status int
		Answer []struct {
			Type int
			TTL  int64
			Data string
		}
	}
	if err := json.Unmarshal(payload, &doc); err != nil || doc.Status != 0 {
		return nil, 0, errors.New("invalid DNS-over-HTTPS response")
	}
	var ips []netip.Addr
	ttl := int64(maxDNSTTL / time.Second)
	for _, answer := range doc.Answer {
		if answer.Type != kind {
			continue
		}
		ip, err := netip.ParseAddr(answer.Data)
		if err != nil || !publicIP(ip) || (kind == dnsA) != ip.Is4() {
			return nil, 0, errors.New("DNS-over-HTTPS returned an invalid destination")
		}
		ttl = min(ttl, answer.TTL)
		ips = append(ips, ip)
	}
	return ips, time.Duration(max(ttl, 0)) * time.Second, nil
}

type limitedBytes []byte

// Write appends the entire chunk. The caller enforces the response size limit.
func (b *limitedBytes) Write(p []byte) (int, error) {
	*b = append(*b, p...)
	return len(p), nil
}
