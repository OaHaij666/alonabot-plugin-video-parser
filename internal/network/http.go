// Package network 负责公网请求、域名解析和上游代理连接，建立连接前校验目标地址。
package network

import (
	"context"
	"errors"
	"fmt"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/diagnostic"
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
func NewTransport(options Options) (*http.Transport, error) {
	dial, err := upstreamDial(options.Proxy)
	if err != nil {
		return nil, err
	}
	resolver, err := newResolver(options.DNS, dial)
	if err != nil {
		return nil, err
	}
	return &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			return dialPublic(ctx, network, address, resolver, dial)
		},
		ForceAttemptHTTP2:      true,
		TLSHandshakeTimeout:    tlsTimeout,
		ResponseHeaderTimeout:  responseTimeout,
		IdleConnTimeout:        idleTimeout,
		MaxResponseHeaderBytes: maxResponseHeaders,
	}, nil
}

// NewClient 创建可选用上游代理的公网客户端。调用方负责关闭空闲连接。
func NewClient(options Options) (*http.Client, error) {
	tr, err := NewTransport(options)
	if err != nil {
		return nil, err
	}
	return &http.Client{
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return errors.New("too many redirects")
			}
			// 重定向时只保留来源站点，避免通过 Referer 泄露签名参数。
			if ref, err := url.Parse(req.Referer()); err == nil && CheckURL(ref) == nil {
				req.Header.Set("Referer", ref.Scheme+"://"+ref.Host+"/")
			} else {
				req.Header.Del("Referer")
			}
			return CheckURL(req.URL)
		},
	}, nil
}

// Do 在调用方处理响应前记录 HTTP 状态，不读取响应体或输出请求地址。
func Do(client *http.Client, req *http.Request) (*http.Response, error) {
	start := time.Now()
	resp, err := client.Do(req)
	reason := diagnostic.Reason(err)
	if err == nil && resp.StatusCode != http.StatusOK {
		reason = fmt.Sprintf("http_%d", resp.StatusCode)
	}
	diagnostic.Record(req.Context(), "http", start, reason)
	return resp, err
}

// Get 仅在收到 HTTP 200 时返回响应。调用方须使用仅允许访问公网的客户端，并在读取后关闭响应体。
func Get(ctx context.Context, client *http.Client, u *url.URL, headers http.Header) (*http.Response, error) {
	if err := CheckURL(u); err != nil {
		diagnostic.Record(ctx, "http", time.Now(), "invalid_url")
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
	resp, err := Do(client, req)
	if err != nil {
		return nil, &requestError{"source request failed", err}
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("source returned HTTP %d", resp.StatusCode)
	}
	return resp, nil
}
