package bilibili

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/diagnostic"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

const (
	dynamicHost     = "t.bilibili.com"
	dynamicPath     = "/x/polymer/web-dynamic/v1/detail"
	dynamicTimeout  = 8 * time.Second
	maxForwardDepth = 4 // 至多经过四层转发后读取原稿件。
)

var (
	dynamicIDPattern = regexp.MustCompile(`^[1-9][0-9]{0,19}$`)
	archiveBV        = regexp.MustCompile(`^BV[0-9A-Za-z]{10}$`)
)

// dynamicID 只识别 B 站的两种动态分享路径，不从任意页面猜测动态编号。
func dynamicID(host, path string) string {
	path = strings.TrimSuffix(path, "/")
	var id string
	switch host {
	case dynamicHost:
		id = strings.TrimPrefix(path, "/")
	case pageHost:
		id, _ = strings.CutPrefix(path, "/opus/")
	}
	if !dynamicIDPattern.MatchString(id) {
		return ""
	}
	return id
}

type dynamicItem struct {
	ID      string `json:"id_str"`
	Type    string
	Modules struct {
		Dynamic struct {
			Major struct {
				Type    string
				Archive struct{ BVID string }
			}
		} `json:"module_dynamic"`
	}
	Original *dynamicItem `json:"orig"`
}

// dynamicArchive 只顺着转发的原动态找标准视频稿件，不检查正文、附件推荐或站外链接。
func dynamicArchive(item *dynamicItem, requestedID string) string {
	if item == nil || item.ID != requestedID {
		return ""
	}
	seen := make(map[string]bool, maxForwardDepth+1)
	for depth := 0; item != nil && depth <= maxForwardDepth; depth, item = depth+1, item.Original {
		if !dynamicIDPattern.MatchString(item.ID) || seen[item.ID] {
			return ""
		}
		seen[item.ID] = true
		if item.Type == "DYNAMIC_TYPE_FORWARD" {
			continue
		}
		major := item.Modules.Dynamic.Major
		if item.Type == "DYNAMIC_TYPE_AV" && major.Type == "MAJOR_TYPE_ARCHIVE" && archiveBV.MatchString(major.Archive.BVID) {
			return major.Archive.BVID
		}
		return ""
	}
	return ""
}

// lookupDynamic 只让固定详情接口读取登录态；解析出的稿件会重新走游客策略。
func lookupDynamic(ctx context.Context, client *http.Client, id, session string) (string, error) {
	ctx, cancel := context.WithTimeout(diagnostic.Strategy(ctx, "bilibili_dynamic"), dynamicTimeout)
	defer cancel()
	start := time.Now()
	var data struct{ Item *dynamicItem }
	err := get(ctx, fixedOriginClient(client), dynamicPath, url.Values{"id": {id}}, session, &data)
	if err != nil {
		diagnostic.Record(ctx, "metadata", start, "detail_unavailable")
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", video.ErrUnavailable
	}
	bvid := dynamicArchive(data.Item, id)
	if bvid == "" {
		diagnostic.Record(ctx, "metadata", start, "no_video")
		return "", video.ErrUnavailable
	}
	diagnostic.Record(ctx, "metadata", start, "ok")
	return bvid, nil
}
