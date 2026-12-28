// Package network 负责公网请求、域名解析和上游代理连接，建立连接前校验目标地址。
package network

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
)

// transport 将域名解析和实际连接绑定到同一组已校验的公网地址。
func transport(dial dialFunc, lookup lookupIP) *http.Transport {
	return &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			return dialPublic(ctx, network, address, dial, lookup)
		},
		ForceAttemptHTTP2:      true,
		TLSHandshakeTimeout:    tlsTimeout,
		ResponseHeaderTimeout:  responseTimeout,
		IdleConnTimeout:        idleTimeout,
		MaxResponseHeaderBytes: maxResponseHeaders,
	}
}

// NewClient 通过指定的上游代理和 DNS 访问公网，任务结束时关闭空闲连接。
func NewClient(ctx context.Context, operatorProxy, dnsOverHTTPS string) (*http.Client, error) {
	tr, err := NewTransport(operatorProxy, dnsOverHTTPS)
	if err != nil {
		return nil, err
	}
	context.AfterFunc(ctx, tr.CloseIdleConnections)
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
		return nil, errors.New("invalid request")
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
		return nil, errors.New("source request failed")
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("source returned HTTP %d", resp.StatusCode)
	}
	return resp, nil
}
