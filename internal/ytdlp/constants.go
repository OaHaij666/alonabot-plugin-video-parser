package ytdlp

import "time"

const (
	extractTimeout        = 30 * time.Second
	maxMetadataBytes      = 1 << 20
	metadataSocketSeconds = "8"
	streamSocketSeconds   = "12"
	noRetries             = "0"
	executable            = "yt-dlp"
)
