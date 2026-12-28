package ytdlp

import "time"

const (
	proxyHeaderTimeout = 5 * time.Second
	proxyIdleTimeout   = 10 * time.Second
	maxProxyHeaders    = 64 << 10
	maxProxyBody       = 2 << 20

	extractTimeout        = 30 * time.Second
	maxMetadataBytes      = 1 << 20
	metadataSocketSeconds = "8"
	streamSocketSeconds   = "12"
	noRetries             = "0"
	executable            = "yt-dlp"
)
