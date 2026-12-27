package bilibili

import "time"

const (
	shortHost = "b23.tv"
	pageHost  = "www.bilibili.com"
	partKey   = "p"

	apiHost       = "api.bilibili.com"
	viewPath      = "/x/web-interface/view"
	playPath      = "/x/player/playurl"
	referer       = "https://" + pageHost + "/"
	publicTimeout = 30 * time.Second
	maxAPIBytes   = 512 << 10
	quality720p   = "64"
	quality360p   = "16"
	mp4Flag       = "1"
)
