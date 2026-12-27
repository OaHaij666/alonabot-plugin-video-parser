package resolve

import "time"

const (
	externalTimeout    = 8 * time.Second
	redirectTimeout    = 10 * time.Second
	maxResolverBytes   = 64 << 10
	maxResolverSeconds = 86400
)
