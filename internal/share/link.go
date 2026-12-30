// Package share 从文本、隐藏链接和 OneBot 分享卡片中提取视频链接。
package share

import (
	"encoding/json"
	"strings"

	"github.com/AlonaBot/AlonaBot/sdk/message"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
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

// Slot 将作品绑定到原消息中固定的协同位置。
type Slot struct {
	Position int  // 从 1 开始，跳过禁用平台时保留原编号。
	Single   bool // 过滤前只有一个不同作品时，使用消息级仲裁。
	Item     parser.Match
}

// Slots 按 [Select] 的顺序为前五个不同作品编号，再筛选本机允许的平台。
// 本机解析额度由调度方控制，不影响候选位置。
func Slots(factory *parser.Factory, chain message.Chain, allowed func(string) bool) []Slot {
	items := Select(factory, chain, 5, func(string) bool { return true })
	var slots []Slot
	for i, item := range items {
		if allowed(item.Platform) {
			slots = append(slots, Slot{Position: i + 1, Single: len(items) == 1, Item: item})
		}
	}
	return slots
}

// Select 按消息段顺序选择允许解析的不同作品，正文先于隐藏链接，每张分享卡片至多贡献一个作品。
func Select(factory *parser.Factory, chain message.Chain, limit int, allowed func(string) bool) []parser.Match {
	var items []parser.Match
	seen := map[string]bool{}
	match := func(raw string) (parser.Match, bool) {
		item, ok := factory.ResolvableURL(raw)
		if !ok || !allowed(item.Platform) {
			return parser.Match{}, false
		}
		key := item.Key()
		if seen[key] {
			return parser.Match{}, false
		}
		seen[key] = true
		items = append(items, item)
		return item, true
	}
	addText := func(text string) {
		for raw := range link.Candidates(text) {
			match(raw)
			if len(items) >= limit {
				break
			}
		}
	}
	for _, segment := range chain {
		if len(items) >= limit {
			break
		}
		switch segment := segment.(type) {
		case message.TextSegment:
			addText(segment.Text)
			for _, entity := range segment.Entities {
				if len(items) >= limit {
					break
				}
				if entity.Type == message.EntityTextLink {
					match(entity.URL)
				}
			}
		case message.MarkdownSegment:
			addText(segment.Content)
		case message.ExtensionSegment:
			shareLink(match, segment)
		}
	}
	return items
}

// shareLink 仅解析支持的 OneBot 扩展，忽略超出大小限制的卡片。
func shareLink(match func(string) (parser.Match, bool), ext message.ExtensionSegment) (parser.Match, bool) {
	if ext.AdapterID != oneBotAdapter || ext.Version != shareVersion || len(ext.PayloadJSON) > maxShareJSON ||
		(ext.Name != jsonCard && ext.Name != shareCard) {
		return parser.Match{}, false
	}
	return linkInShareJSON(match, json.RawMessage(ext.PayloadJSON), 0)
}

// linkInShareJSON 按固定顺序检查卡片字段，兼容内层 JSON 被转义的消息。
func linkInShareJSON(match func(string) (parser.Match, bool), raw json.RawMessage, depth int) (parser.Match, bool) {
	if depth >= maxShareDepth {
		return parser.Match{}, false
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err == nil && object != nil {
		for _, key := range urlFields {
			var candidate string
			if json.Unmarshal(object[key], &candidate) == nil {
				if item, ok := match(strings.TrimSpace(candidate)); ok {
					return item, true
				}
			}
		}
		for _, key := range containerFields {
			if item, ok := linkInShareJSON(match, object[key], depth+1); ok {
				return item, true
			}
		}
		return parser.Match{}, false
	}
	var text string
	if json.Unmarshal(raw, &text) == nil && strings.HasPrefix(strings.TrimSpace(text), "{") {
		return linkInShareJSON(match, json.RawMessage(text), depth+1)
	}
	return parser.Match{}, false
}
