package safehttp

import "time"

const (
	httpPort           = "80"
	httpsPort          = "443"
	dialTimeout        = 5 * time.Second
	dnsTimeout         = 5 * time.Second
	tlsTimeout         = 8 * time.Second
	responseTimeout    = 12 * time.Second
	idleTimeout        = 30 * time.Second
	maxResponseHeaders = 128 << 10
	maxRedirects       = 8
	browserAgent       = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/131.0.0.0 Safari/537.36"

	proxyHeaderTimeout  = 5 * time.Second
	proxyIdleTimeout    = 10 * time.Second
	proxyConnectTimeout = 8 * time.Second
	maxProxyHeaders     = 64 << 10
	maxProxyBody        = 2 << 20
	maxConnectHeaders   = 32 << 10

	dnsA           = 1
	dnsAAAA        = 28
	maxDNSHosts    = 256
	maxDNSResponse = 64 << 10
	maxDNSTTL      = 5 * time.Minute
)
