package safehttp

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// Proxy exposes an ephemeral, forward-only HTTP proxy for a trusted extractor subprocess.
// It validates the actual dial target, including redirects and extractor-selected hosts.
func Proxy(ctx context.Context, operatorProxy, dnsOverHTTPS string) (string, error) {
	dial, err := configuredDial(operatorProxy, dnsOverHTTPS)
	if err != nil {
		return "", err
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	transport := client(dial).Transport.(*http.Transport)
	server := &http.Server{
		ReadHeaderTimeout: proxyHeaderTimeout,
		IdleTimeout:       proxyIdleTimeout,
		MaxHeaderBytes:    maxProxyHeaders,
		BaseContext:       func(net.Listener) context.Context { return ctx },
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodConnect {
				tunnel(w, r, dial)
				return
			}
			if CheckURL(r.URL) != nil || r.URL.Scheme != "http" || (r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost) {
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

func tunnel(w http.ResponseWriter, r *http.Request, dial dialFunc) {
	_, port, err := net.SplitHostPort(r.Host)
	if err != nil || port != httpsPort || CheckURL(&url.URL{Scheme: "https", Host: r.Host}) != nil {
		http.Error(w, "invalid tunnel target", http.StatusBadRequest)
		return
	}
	conn, err := dial(r.Context(), "tcp", r.Host)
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
