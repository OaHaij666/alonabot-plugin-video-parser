package network

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

const (
	httpPort = "80"
	// HTTPSPort 是 HTTPS 请求和 CONNECT 隧道允许的唯一目标端口。
	HTTPSPort   = "443"
	dialTimeout = 5 * time.Second
	dnsTimeout  = 5 * time.Second
)

var directDial = (&net.Dialer{Timeout: dialTimeout}).DialContext
var globalIPv6 = netip.MustParsePrefix("2000::/3")

// ErrInvalidURL 表示请求地址未通过发送前的检查。
var ErrInvalidURL = errors.New("invalid HTTP URL")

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
	if ip.Is6() && !globalIPv6.Contains(ip) {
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
		return ErrInvalidURL
	}
	if port := u.Port(); port != "" && (u.Scheme == "https" && port != HTTPSPort || u.Scheme == "http" && port != httpPort) {
		return fmt.Errorf("%w: unsupported HTTP port", ErrInvalidURL)
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil && !publicIP(ip) {
		return fmt.Errorf("%w: non-public destination", ErrInvalidURL)
	}
	return nil
}

type dialFunc func(context.Context, string, string) (net.Conn, error)

// dialPublic 拒绝含非公网地址的解析结果，向上游传递校验后的 IP，避免二次解析。
func dialPublic(ctx context.Context, network, address string, next dialFunc) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil || (port != HTTPSPort && port != httpPort) {
		return nil, errors.New("unsupported destination")
	}
	host = strings.TrimSuffix(host, ".")
	if !strings.Contains(host, ".") && !strings.Contains(host, ":") {
		return nil, errors.New("destination must be a public host")
	}
	lookup, cancel := context.WithTimeout(ctx, dnsTimeout)
	ips, err := net.DefaultResolver.LookupNetIP(lookup, "ip", host)
	cancel()
	if err != nil {
		return nil, &requestError{"destination lookup failed", err}
	}
	if len(ips) == 0 {
		return nil, errors.New("no destination addresses")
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
			var conn net.Conn
			conn, err = next(ctx, network, net.JoinHostPort(ip.String(), port))
			if err == nil {
				return conn, nil
			}
		}
	}
	return nil, &requestError{"destination connection failed", err}
}
