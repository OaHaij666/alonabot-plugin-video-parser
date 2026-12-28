package ytdlp

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/network"
)

// startProxy 为本次 yt-dlp 进程启动回环代理，任务结束时关闭监听和空闲连接。
func startProxy(ctx context.Context, operatorProxy, dnsOverHTTPS string) (string, error) {
	transport, err := network.NewTransport(operatorProxy, dnsOverHTTPS)
	if err != nil {
		return "", err
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return "", err
	}

	server := &http.Server{
		ReadHeaderTimeout: proxyHeaderTimeout,
		IdleTimeout:       proxyIdleTimeout,
		MaxHeaderBytes:    maxProxyHeaders,
		BaseContext:       func(net.Listener) context.Context { return ctx },
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodConnect {
				tunnel(w, r, transport)
				return
			}
			if network.CheckURL(r.URL) != nil || r.URL.Scheme != "http" || (r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost) {
				http.Error(w, "invalid proxy request", http.StatusBadRequest)
				return
			}
			req := r.Clone(r.Context())
			req.RequestURI, req.Host = "", req.URL.Host
			req.Body = http.MaxBytesReader(w, req.Body, maxProxyBody)
			removeHopHeaders(req.Header)
			resp, err := transport.RoundTrip(req)
			if err != nil {
				http.Error(w, "destination unavailable", http.StatusBadGateway)
				return
			}
			defer resp.Body.Close()
			removeHopHeaders(resp.Header)
			for key, vals := range resp.Header {
				w.Header()[key] = vals
			}
			w.WriteHeader(resp.StatusCode)
			_, _ = io.Copy(w, resp.Body)
		}),
	}
	go func() {
		<-ctx.Done()
		_ = server.Close()
		transport.CloseIdleConnections()
	}()
	go func() { _ = server.Serve(listener) }()
	return "http://" + listener.Addr().String(), nil
}

// tunnel 只转发标准 HTTPS 端口，拨号时沿用普通请求的公网地址检查。
func tunnel(w http.ResponseWriter, r *http.Request, transport *http.Transport) {
	_, port, err := net.SplitHostPort(r.Host)
	if err != nil || port != network.HTTPSPort || network.CheckURL(&url.URL{Scheme: "https", Host: r.Host}) != nil {
		http.Error(w, "invalid tunnel target", http.StatusBadRequest)
		return
	}
	conn, err := transport.DialContext(r.Context(), "tcp", r.Host)
	if err != nil {
		http.Error(w, "destination unavailable", http.StatusBadGateway)
		return
	}
	defer conn.Close()
	local, buffered, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return
	}
	defer local.Close()
	if _, err = buffered.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil || buffered.Flush() != nil {
		return
	}
	stop := context.AfterFunc(r.Context(), func() { local.Close(); conn.Close() })
	defer stop()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = io.Copy(conn, buffered)
		_ = conn.Close()
	}()
	_, _ = io.Copy(local, conn)
	_ = local.Close()
	<-done
}

// removeHopHeaders 移除仅适用于当前连接的头，包括 Connection 点名的字段。
func removeHopHeaders(headers http.Header) {
	for _, field := range headers.Values("Connection") {
		for _, token := range strings.Split(field, ",") {
			headers.Del(strings.TrimSpace(token))
		}
	}
	for _, name := range []string{"Connection", "Proxy-Connection", "Proxy-Authenticate", "Proxy-Authorization", "Keep-Alive", "TE", "Trailer", "Transfer-Encoding", "Upgrade"} {
		headers.Del(name)
	}
}
