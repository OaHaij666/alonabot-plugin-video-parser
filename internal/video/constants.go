package video

import "time"

const (
	maxHeaderValueBytes = 1024
	maxHLSAttempts      = 3
	maxMetadataRunes    = 240
	formatTimeout       = time.Minute
	trackTimeout        = 30 * time.Second
	maxPlaylistBytes    = 512 << 10
	maxSegmentSeconds   = 3600
	maxSegments         = 2048

	helperWaitDelay = 2 * time.Second
	probeTimeout    = 8 * time.Second
	mergeTimeout    = 20 * time.Second
	maxProbeBytes   = 64 << 10
	maxAllocation   = "67108864" // ffmpeg 和 ffprobe 的单次分配上限，单位为字节。
)
