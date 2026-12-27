package autoparse

import (
	"encoding/json"
	"strings"

	"github.com/AlonaBot/AlonaBot/sdk/message"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser"
)

const maxShareJSON = 32 << 10

// messageLink 按消息段顺序查找链接，同一文本段先查正文再查隐藏链接。
func (p *handler) messageLink(chain message.Chain) (parser.Match, bool) {
	for _, segment := range chain {
		switch segment := segment.(type) {
		case message.TextSegment:
			if item, ok := p.factory.FindResolvable(segment.Text); ok {
				return item, true
			}
			for _, entity := range segment.Entities {
				if item, ok := p.factory.ResolvableURL(entity.URL); entity.Type == message.EntityTextLink && ok {
					return item, true
				}
			}
		case message.MarkdownSegment:
			if item, ok := p.factory.FindResolvable(segment.Content); ok {
				return item, true
			}
		case message.ExtensionSegment:
			if item, ok := p.shareLink(segment); ok {
				return item, true
			}
		}
	}
	return parser.Match{}, false
}

func (p *handler) shareLink(ext message.ExtensionSegment) (parser.Match, bool) {
	if ext.AdapterID != "onebot11" || ext.Version != 1 || len(ext.PayloadJSON) > maxShareJSON ||
		(ext.Name != "onebot11.json" && ext.Name != "onebot11.share") {
		return parser.Match{}, false
	}
	return p.linkInShareJSON(json.RawMessage(ext.PayloadJSON), 0)
}

// linkInShareJSON 按固定顺序检查卡片字段，兼容内层 JSON 被转义的消息。
func (p *handler) linkInShareJSON(raw json.RawMessage, depth int) (parser.Match, bool) {
	if depth >= 10 {
		return parser.Match{}, false
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err == nil && object != nil {
		for _, key := range []string{"jumpUrl", "jump_url", "qqdocurl", "shortUrl", "short_url", "url", "webUrl", "web_url", "link", "pcUrl", "pc_url"} {
			var candidate string
			if json.Unmarshal(object[key], &candidate) == nil {
				if item, ok := p.factory.ResolvableURL(strings.TrimSpace(candidate)); ok {
					return item, true
				}
			}
		}
		for _, key := range []string{"meta", "detail_1", "news", "video", "detail", "share", "content", "data"} {
			if item, ok := p.linkInShareJSON(object[key], depth+1); ok {
				return item, true
			}
		}
		return parser.Match{}, false
	}
	var text string
	if json.Unmarshal(raw, &text) == nil && strings.HasPrefix(strings.TrimSpace(text), "{") {
		return p.linkInShareJSON(json.RawMessage(text), depth+1)
	}
	return parser.Match{}, false
}
