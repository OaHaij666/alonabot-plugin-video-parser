// Package network 负责公网请求、域名解析和上游代理连接，建立连接前校验目标地址。
package network

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"time"
)

const (
	tlsTimeout         = 8 * time.Second
	responseTimeout    = 12 * time.Second
	idleTimeout        = 30 * time.Second
	maxResponseHeaders = 128 << 10
	maxRedirects       = 8
	browserAgent       = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/131.0.0.0 Safari/537.36"
)

type requestError struct {
	message string
	cause   error
}

// Error 仅输出失败阶段，避免日志包含签名链接或代理凭证。
func (e *requestError) Error() string { return e.message }

// Unwrap 供调用方判断取消、超时等底层原因。
func (e *requestError) Unwrap() error { return e.cause }

// NewTransport 让 HTTP 请求和 CONNECT 隧道共用相同的公网拨号策略。
func NewTransport(operatorProxy string) (*http.Transport, error) {
	dial, err := upstreamDial(operatorProxy)
	if err != nil {
		return nil, err
	}
	return &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			return dialPublic(ctx, network, address, dial)
		},
		ForceAttemptHTTP2:      true,
		TLSHandshakeTimeout:    tlsTimeout,
		ResponseHeaderTimeout:  responseTimeout,
		IdleConnTimeout:        idleTimeout,
		MaxResponseHeaderBytes: maxResponseHeaders,
	}, nil
}

// NewClient 创建可选用上游代理的公网客户端。调用方负责关闭空闲连接。
func NewClient(operatorProxy string) (*http.Client, error) {
	tr, err := NewTransport(operatorProxy)
	if err != nil {
		return nil, err
	}
	return &http.Client{
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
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
	}, nil
}

// Get returns an HTTP 200 response. The caller must close its body and supply a client that enforces address checks.
func Get(ctx context.Context, client *http.Client, u *url.URL, headers http.Header) (*http.Response, error) {
	if err := CheckURL(u); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, &requestError{"invalid request", err}
	}
	req.Header = headers.Clone()
	if req.Header == nil {
		req.Header = make(http.Header)
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", browserAgent)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, &requestError{"source request failed", err}
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("source returned HTTP %d", resp.StatusCode)
	}
	return resp, nil
}
