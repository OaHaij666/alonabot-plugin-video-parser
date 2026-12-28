package network

import "time"

const (
	httpPort = "80"
	// HTTPSPort 是 HTTPS 请求和 CONNECT 隧道允许的唯一目标端口。
	HTTPSPort          = "443"
	dialTimeout        = 5 * time.Second
	dnsTimeout         = 5 * time.Second
	tlsTimeout         = 8 * time.Second
	responseTimeout    = 12 * time.Second
	idleTimeout        = 30 * time.Second
	maxResponseHeaders = 128 << 10
	maxRedirects       = 8
	browserAgent       = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/131.0.0.0 Safari/537.36"

	proxyConnectTimeout = 8 * time.Second
	maxConnectHeaders   = 32 << 10

	dnsA           = 1
	dnsAAAA        = 28
	maxDNSHosts    = 256
	maxDNSResponse = 64 << 10
	maxDNSTTL      = 5 * time.Minute
)
