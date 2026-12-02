package bot

import (
	"encoding/json"
	"strings"

	"github.com/AlonaBot/AlonaBot/sdk/message"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
)

const maxShareJSON = 32 << 10

func messageLink(chain message.Chain) (link.Link, bool) {
	for _, segment := range chain {
		switch segment := segment.(type) {
		case message.TextSegment:
			if item, ok := link.FindResolvable(segment.Text); ok {
				return item, true
			}
			for _, entity := range segment.Entities {
				if item, ok := link.Parse(entity.URL); entity.Type == message.EntityTextLink && ok && item.CanResolve() {
					return item, true
				}
			}
		case message.MarkdownSegment:
			if item, ok := link.FindResolvable(segment.Content); ok {
				return item, true
			}
		case message.ExtensionSegment:
			if item, ok := shareLink(segment, true); ok {
				return item, true
			}
		}
	}
	return link.Link{}, false
}

func cardLink(chain message.Chain) (link.Link, bool) {
	for _, segment := range chain {
		if ext, ok := segment.(message.ExtensionSegment); ok {
			if item, ok := shareLink(ext, false); ok {
				return item, true
			}
		}
	}
	return link.Link{}, false
}

func shareLink(ext message.ExtensionSegment, resolvableOnly bool) (link.Link, bool) {
	if ext.AdapterID != "onebot11" || ext.Version != 1 || len(ext.PayloadJSON) > maxShareJSON ||
		(ext.Name != "onebot11.json" && ext.Name != "onebot11.share") {
		return link.Link{}, false
	}
	return linkInShareJSON(json.RawMessage(ext.PayloadJSON), 0, resolvableOnly)
}

// Decode escaped JSON envelopes and inspect URL fields in a consistent order.
func linkInShareJSON(raw json.RawMessage, depth int, resolvableOnly bool) (link.Link, bool) {
	if depth >= 10 {
		return link.Link{}, false
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err == nil && object != nil {
		for _, key := range []string{"jumpUrl", "jump_url", "qqdocurl", "shortUrl", "short_url", "url", "webUrl", "web_url", "link", "pcUrl", "pc_url"} {
			var candidate string
			if json.Unmarshal(object[key], &candidate) == nil {
				if item, ok := link.Parse(strings.TrimSpace(candidate)); ok && (!resolvableOnly || item.CanResolve()) {
					return item, true
				}
			}
		}
		for _, key := range []string{"meta", "detail_1", "news", "video", "detail", "share", "content", "data"} {
			if item, ok := linkInShareJSON(object[key], depth+1, resolvableOnly); ok {
				return item, true
			}
		}
		return link.Link{}, false
	}
	var text string
	if json.Unmarshal(raw, &text) == nil && strings.HasPrefix(strings.TrimSpace(text), "{") {
		return linkInShareJSON(json.RawMessage(text), depth+1, resolvableOnly)
	}
	return link.Link{}, false
}
