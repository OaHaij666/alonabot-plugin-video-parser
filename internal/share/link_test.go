package share

import (
	"strings"
	"testing"

	native "github.com/AlonaBot/AlonaBot/contracts/message"
	"github.com/AlonaBot/AlonaBot/sdk/message"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser"
)

func TestQQShareLink(t *testing.T) {
	factory := parser.NewFactory()
	outer := struct {
		Data string `json:"data"`
	}{Data: `{"data":"{\"meta\":{\"detail_1\":{\"qqdocurl\":\"https://b23.tv/demo123?token=private\"}}}"}`}
	card := native.Extension("onebot11", "onebot11.json", 1, outer)
	item, ok := Find(factory, message.Chain{message.Mention("bot"), card})
	if !ok || item.Platform != "bilibili" || item.SafeURL() != "https://b23.tv/demo123" {
		t.Fatalf("Find = %#v, %t", item, ok)
	}
	for _, invalid := range []message.Segment{
		native.Extension("other", "onebot11.json", 1, outer),
		native.Extension("onebot11", "onebot11.json", 2, outer),
		native.Extension("onebot11", "onebot11.json", 1, map[string]string{"desc": "https://b23.tv/demo123"}),
		native.Extension("onebot11", "onebot11.json", 1, map[string]string{"url": "https://b23.tv/demo123", "desc": strings.Repeat("x", maxShareJSON)}),
	} {
		if _, ok := Find(factory, message.Chain{invalid}); ok {
			t.Error("Find accepted an unsupported envelope")
		}
	}
}
