package network

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
)

// Options 让同一任务的页面请求、媒体下载和工具代理使用相同的出口策略。
// 零值表示直连并使用系统 DNS。
type Options struct {
	Proxy string
	DNS   string
}

// newResolver 为当前传输层选择解析器，不更改进程的默认解析器。
// 只有预设的 DNS 服务可使用 853 端口，媒体目标仍由 dialPublic 校验。
func newResolver(provider string, dial dialFunc) (*net.Resolver, error) {
	var address, name string
	switch provider {
	case "", "system":
		return net.DefaultResolver, nil
	case "google":
		address, name = "8.8.8.8:853", "dns.google"
	case "cloudflare":
		address, name = "1.1.1.1:853", "one.one.one.one"
	default:
		return nil, errors.New("unsupported DNS provider")
	}

	// 固定引导地址避免循环查询；使用服务名校验证书。返回流式连接，
	// 由 Go 解析器负责 DNS 长度前缀、查询和应答匹配。
	return &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
			ctx, cancel := context.WithTimeout(ctx, dnsTimeout)
			defer cancel()
			conn, err := dial(ctx, "tcp", address)
			if err != nil {
				return nil, err
			}
			secure := tls.Client(conn, &tls.Config{ServerName: name, MinVersion: tls.VersionTLS12})
			if err := secure.HandshakeContext(ctx); err != nil {
				conn.Close()
				return nil, &requestError{"DNS TLS handshake failed", err}
			}
			return secure, nil
		},
	}, nil
}
