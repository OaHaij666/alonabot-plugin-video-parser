package network

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestConnectHeaderLimit(t *testing.T) {
	for _, size := range []int{16, maxConnectHeaders} {
		proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Padding", strings.Repeat("a", size))
			w.WriteHeader(http.StatusOK)
		}))
		dial, err := upstreamDial(proxy.URL)
		if err != nil {
			t.Fatal(err)
		}
		conn, err := dial(t.Context(), "tcp", "1.1.1.1:443")
		if conn != nil {
			conn.Close()
		}
		proxy.Close()
		if (err != nil) != (size == maxConnectHeaders) {
			t.Errorf("CONNECT with %d bytes of padding: %v", size, err)
		}
	}
}
