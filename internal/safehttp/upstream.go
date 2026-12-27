package safehttp

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/url"
	"time"
)

var directDial = (&net.Dialer{Timeout: dialTimeout}).DialContext

// ClientThrough uses a trusted HTTP(S) proxy after validating and pinning each destination IP.
func ClientThrough(ctx context.Context, operatorProxy, dnsOverHTTPS string) (*http.Client, error) {
	dial, err := configuredDial(operatorProxy, dnsOverHTTPS)
	if err != nil {
		return nil, err
	}
	c := client(dial)
	context.AfterFunc(ctx, c.CloseIdleConnections)
	return c, nil
}

func configuredDial(operatorProxy, dnsOverHTTPS string) (dialFunc, error) {
	dial, err := upstreamDial(operatorProxy)
	if err != nil {
		return nil, err
	}
	resolve, err := jsonDNS(dnsOverHTTPS, dial)
	if err != nil {
		return nil, err
	}
	return guardDial(dial, resolve), nil
}

func upstreamDial(raw string) (dialFunc, error) {
	if raw == "" {
		return directDial, nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("invalid operator proxy URL")
	}
	port := u.Port()
	if port == "" {
		port = httpPort
		if u.Scheme == "https" {
			port = httpsPort
		}
	}
	proxyAddr := net.JoinHostPort(u.Hostname(), port)
	return func(ctx context.Context, network, destination string) (net.Conn, error) {
		conn, err := directDial(ctx, network, proxyAddr)
		if err != nil {
			return nil, errors.New("operator proxy connection failed")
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
	deadline := time.Now().Add(proxyConnectTimeout)
	if t, ok := ctx.Deadline(); ok && t.Before(deadline) {
		deadline = t
	}
	if err := conn.SetDeadline(deadline); err != nil {
		return nil, err
	}
	if proxy.Scheme == "https" {
		secure := tls.Client(conn, &tls.Config{ServerName: proxy.Hostname(), MinVersion: tls.VersionTLS12})
		if err := secure.HandshakeContext(ctx); err != nil {
			return nil, errors.New("operator proxy TLS handshake failed")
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
		return nil, errors.New("operator proxy CONNECT failed")
	}
	// Keep the response header bounded even when the operator proxy is faulty.
	reader := bufio.NewReader(&headerConn{Conn: conn, remaining: maxConnectHeaders})
	resp, err := http.ReadResponse(reader, req)
	if err != nil || resp.StatusCode != http.StatusOK {
		return nil, errors.New("operator proxy rejected the public IP tunnel")
	}
	if err := conn.SetDeadline(time.Time{}); err != nil {
		return nil, err
	}
	if reader.Buffered() != 0 {
		return nil, errors.New("unexpected bytes in operator proxy handshake")
	}
	return conn, nil
}

type headerConn struct {
	net.Conn
	remaining int
}

// Read bounds reads while parsing the proxy response headers.
func (c *headerConn) Read(p []byte) (int, error) {
	if c.remaining == 0 {
		return 0, errors.New("operator proxy headers exceeded limit")
	}
	n, err := c.Conn.Read(p[:min(len(p), c.remaining)])
	c.remaining -= n
	return n, err
}
