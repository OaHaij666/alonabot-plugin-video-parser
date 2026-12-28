// Package share 从文本、隐藏链接和 OneBot 分享卡片中提取视频链接。
package share

import (
	"encoding/json"
	"strings"

	"github.com/AlonaBot/AlonaBot/sdk/message"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser"
)

const (
	maxShareJSON  = 32 << 10
	maxShareDepth = 10
	oneBotAdapter = "onebot11"
	shareVersion  = 1
	jsonCard      = "onebot11.json"
	shareCard     = "onebot11.share"
)

var containerFields = []string{"meta", "detail_1", "news", "video", "detail", "share", "content", "data"}
var urlFields = []string{"jumpUrl", "jump_url", "qqdocurl", "shortUrl", "short_url", "url", "webUrl", "web_url", "link", "pcUrl", "pc_url"}

// Find 按消息段顺序查找链接，同一文本段先查正文再查隐藏链接。
func Find(factory *parser.Factory, chain message.Chain) (parser.Match, bool) {
	for _, segment := range chain {
		switch segment := segment.(type) {
		case message.TextSegment:
			if item, ok := factory.FindResolvable(segment.Text); ok {
				return item, true
			}
			for _, entity := range segment.Entities {
				if entity.Type != message.EntityTextLink {
					continue
				}
				if item, ok := factory.ResolvableURL(entity.URL); ok {
					return item, true
				}
			}
		case message.MarkdownSegment:
			if item, ok := factory.FindResolvable(segment.Content); ok {
				return item, true
			}
		case message.ExtensionSegment:
			if item, ok := shareLink(factory, segment); ok {
				return item, true
			}
		}
	}
	return parser.Match{}, false
}

// shareLink 仅解析支持的 OneBot 扩展，忽略超出大小限制的卡片。
func shareLink(factory *parser.Factory, ext message.ExtensionSegment) (parser.Match, bool) {
	if ext.AdapterID != oneBotAdapter || ext.Version != shareVersion || len(ext.PayloadJSON) > maxShareJSON ||
		(ext.Name != jsonCard && ext.Name != shareCard) {
		return parser.Match{}, false
	}
	return linkInShareJSON(factory, json.RawMessage(ext.PayloadJSON), 0)
}

// linkInShareJSON 按固定顺序检查卡片字段，兼容内层 JSON 被转义的消息。
func linkInShareJSON(factory *parser.Factory, raw json.RawMessage, depth int) (parser.Match, bool) {
	if depth >= maxShareDepth {
		return parser.Match{}, false
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err == nil && object != nil {
		for _, key := range urlFields {
			var candidate string
			if json.Unmarshal(object[key], &candidate) == nil {
				if item, ok := factory.ResolvableURL(strings.TrimSpace(candidate)); ok {
					return item, true
				}
			}
		}
		for _, key := range containerFields {
			if item, ok := linkInShareJSON(factory, object[key], depth+1); ok {
				return item, true
			}
		}
		return parser.Match{}, false
	}
	var text string
	if json.Unmarshal(raw, &text) == nil && strings.HasPrefix(strings.TrimSpace(text), "{") {
		return linkInShareJSON(factory, json.RawMessage(text), depth+1)
	}
	return parser.Match{}, false
}
