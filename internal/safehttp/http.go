// Package safehttp restricts video fetches to public HTTP endpoints.
package safehttp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

// ErrTooLarge reports that the response exceeded the caller’s byte limit.
var ErrTooLarge = errors.New("response exceeds the configured size limit")

var special = []netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/23"), netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("3fff::/20"),
}

func publicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Zone() != "" {
		return false
	}
	if ip.Is6() && !netip.MustParsePrefix("2000::/3").Contains(ip) {
		return false
	}
	for _, prefix := range special {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

// CheckURL checks the URL and literal IP addresses. The transport must still validate DNS results at dial time.
func CheckURL(u *url.URL) error {
	if u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Opaque != "" || u.Hostname() == "" {
		return errors.New("invalid HTTP URL")
	}
	if port := u.Port(); port != "" && (u.Scheme == "https" && port != "443" || u.Scheme == "http" && port != "80") {
		return errors.New("unsupported HTTP port")
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil && !publicIP(ip) {
		return errors.New("non-public destination")
	}
	return nil
}

type dialFunc func(context.Context, string, string) (net.Conn, error)

func guardDial(next dialFunc, lookup lookupIP) dialFunc {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		return dialPublic(ctx, network, address, next, lookup)
	}
}

func dialPublic(ctx context.Context, network, address string, next dialFunc, resolve lookupIP) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil || (port != "443" && port != "80") {
		return nil, errors.New("unsupported destination")
	}
	host = strings.TrimSuffix(host, ".")
	if !strings.Contains(host, ".") && !strings.Contains(host, ":") {
		return nil, errors.New("destination must be a public host")
	}
	lookup, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ip, ipErr := netip.ParseAddr(host)
	var ips []netip.Addr
	if ipErr == nil {
		ips = []netip.Addr{ip}
	} else {
		ips, err = resolve(lookup, host)
	}
	if err != nil || len(ips) == 0 {
		return nil, errors.New("destination lookup failed")
	}
	for _, ip := range ips {
		if !publicIP(ip) {
			return nil, errors.New("non-public destination")
		}
	}
	// Some CONNECT proxies accept an IPv6 tunnel before discovering that they
	// cannot route it. Prefer IPv4 when both address families are available.
	for _, ipv4 := range []bool{true, false} {
		for _, ip := range ips {
			ip = ip.Unmap()
			if ip.Is4() != ipv4 {
				continue
			}
			conn, err := next(ctx, network, net.JoinHostPort(ip.String(), port))
			if err == nil {
				return conn, nil
			}
		}
	}
	return nil, errors.New("destination connection failed")
}

// New returns a direct client that checks resolved addresses before dialing.
func New() *http.Client { return client(guardDial(directDial, systemLookup)) }

func client(dial dialFunc) *http.Client {
	return &http.Client{
		Transport: &http.Transport{DialContext: dial, ForceAttemptHTTP2: true, TLSHandshakeTimeout: 8 * time.Second,
			ResponseHeaderTimeout: 12 * time.Second, IdleConnTimeout: 30 * time.Second, MaxResponseHeaderBytes: 128 << 10},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 8 {
				return errors.New("too many redirects")
			}
			// Redirects must not relay signed query strings as referrers.
			if ref, err := url.Parse(req.Referer()); err == nil && CheckURL(ref) == nil {
				req.Header.Set("Referer", ref.Scheme+"://"+ref.Host+"/")
			} else {
				req.Header.Del("Referer")
			}
			return CheckURL(req.URL)
		},
	}
}

// Get returns an HTTP 200 response. The caller must close its body and supply a client that enforces address checks.
func Get(ctx context.Context, client *http.Client, u *url.URL, headers http.Header) (*http.Response, error) {
	if err := CheckURL(u); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, errors.New("invalid request")
	}
	req.Header = headers.Clone()
	if req.Header == nil {
		req.Header = make(http.Header)
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/131.0.0.0 Safari/537.36")
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("source request failed")
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("source returned HTTP %d", resp.StatusCode)
	}
	return resp, nil
}

// Copy copies up to limit bytes and checks for an extra byte without writing it.
func Copy(dst io.Writer, src io.Reader, limit int64) error {
	n, err := io.Copy(dst, io.LimitReader(src, limit))
	if err != nil || n < limit {
		return err
	}
	var extra [1]byte
	if _, err := io.ReadFull(src, extra[:]); err == io.EOF {
		return nil
	} else if err != nil {
		return err
	}
	return ErrTooLarge
}
