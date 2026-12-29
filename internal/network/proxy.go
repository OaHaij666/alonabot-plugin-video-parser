package network

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/diagnostic"
)

const (
	proxyConnectTimeout = 8 * time.Second
	maxConnectHeaders   = 32 << 10
)

// CheckProxy 与实际拨号共用地址解析规则，只检查格式，不连接代理。
func CheckProxy(raw string) error {
	_, err := upstreamDial(raw)
	return err
}

func upstreamDial(raw string) (dialFunc, error) {
	if raw == "" {
		return directDial, nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.HasSuffix(u.Host, ":") {
		return nil, errors.New("invalid operator proxy URL")
	}
	port := u.Port()
	if port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return nil, errors.New("invalid operator proxy port")
		}
	} else {
		port = httpPort
		if u.Scheme == "https" {
			port = HTTPSPort
		}
	}
	proxyAddr := net.JoinHostPort(u.Hostname(), port)
	return func(ctx context.Context, network, destination string) (net.Conn, error) {
		start := time.Now()
		conn, err := directDial(ctx, network, proxyAddr)
		if err != nil {
			diagnostic.Record(ctx, "proxy_connect", start, diagnostic.Reason(err))
			return nil, &requestError{"operator proxy connection failed", err}
		}
		result, err := connect(ctx, conn, u, destination)
		if err != nil {
			conn.Close()
			return nil, err
		}
		return result, nil
	}, nil
}

func connect(ctx context.Context, conn net.Conn, proxy *url.URL, destination string) (net.Conn, error) {
	start := time.Now()
	deadline := start.Add(proxyConnectTimeout)
	if t, ok := ctx.Deadline(); ok && t.Before(deadline) {
		deadline = t
	}
	if err := conn.SetDeadline(deadline); err != nil {
		return nil, err
	}
	if proxy.Scheme == "https" {
		secure := tls.Client(conn, &tls.Config{ServerName: proxy.Hostname(), MinVersion: tls.VersionTLS12})
		if err := secure.HandshakeContext(ctx); err != nil {
			diagnostic.Record(ctx, "proxy_tls", start, diagnostic.Reason(err))
			return nil, &requestError{"operator proxy TLS handshake failed", err}
		}
		conn = secure
	}
	req := &http.Request{Method: http.MethodConnect, URL: &url.URL{Host: destination}, Host: destination, Header: http.Header{}}
	if proxy.User != nil {
		password, _ := proxy.User.Password()
		auth := base64.StdEncoding.EncodeToString([]byte(proxy.User.Username() + ":" + password))
		req.Header.Set("Proxy-Authorization", "Basic "+auth)
	}
	if err := req.Write(conn); err != nil {
		return nil, &requestError{"operator proxy CONNECT failed", err}
	}
	// 只限制 CONNECT 响应头的大小，后续隧道数据直接从连接读取。
	reader := bufio.NewReader(io.LimitReader(conn, maxConnectHeaders))
	resp, err := http.ReadResponse(reader, req)
	if err != nil {
		return nil, &requestError{"invalid operator proxy response", err}
	}
	if resp.StatusCode != http.StatusOK {
		diagnostic.Record(ctx, "proxy_connect", start, fmt.Sprintf("http_%d", resp.StatusCode))
		return nil, fmt.Errorf("operator proxy CONNECT returned HTTP %d", resp.StatusCode)
	}
	if err := conn.SetDeadline(time.Time{}); err != nil {
		return nil, err
	}
	if reader.Buffered() != 0 {
		return nil, errors.New("unexpected bytes in operator proxy handshake")
	}
	return conn, nil
}
