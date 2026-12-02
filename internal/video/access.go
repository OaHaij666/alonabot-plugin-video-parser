package video

import (
	"context"
	"net/http"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/safehttp"
)

type access struct {
	client        *http.Client
	operatorProxy string
	dnsOverHTTPS  string
}

func newAccess(ctx context.Context, operatorProxy, dnsOverHTTPS string) (*access, error) {
	client, err := safehttp.ClientThrough(ctx, operatorProxy, dnsOverHTTPS)
	if err != nil {
		return nil, err
	}
	return &access{client: client, operatorProxy: operatorProxy, dnsOverHTTPS: dnsOverHTTPS}, nil
}

func (a *access) close() { a.client.CloseIdleConnections() }
