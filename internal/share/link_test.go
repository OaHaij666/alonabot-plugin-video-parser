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
	allowed := func(string) bool { return true }
	items := Select(factory, message.Chain{message.Mention("bot"), card}, 1, allowed)
	if len(items) != 1 {
		t.Fatal("missing share")
	}
	item := items[0]
	if item.Platform != "bilibili" || item.SafeURL() != "https://b23.tv/demo123" {
		t.Fatalf("unexpected platform %s", item.Platform)
	}
	for _, invalid := range []message.Segment{
		native.Extension("other", "onebot11.json", 1, outer),
		native.Extension("onebot11", "onebot11.json", 2, outer),
		native.Extension("onebot11", "onebot11.json", 1, map[string]string{"desc": "https://b23.tv/demo123"}),
		native.Extension("onebot11", "onebot11.json", 1, map[string]string{"url": "https://b23.tv/demo123", "desc": strings.Repeat("x", maxShareJSON)}),
	} {
		if len(Select(factory, message.Chain{invalid}, 1, allowed)) != 0 {
			t.Error("Find accepted an unsupported envelope")
		}
	}
}

func TestSlotsPreservePositionsAcrossPlatforms(t *testing.T) {
	factory := parser.NewFactory()
	chain := message.Chain{
		message.Text("https://v.douyin.com/demo/ av1"),
		native.Extension("onebot11", "onebot11.share", 1, map[string]string{"url": "https://www.bilibili.com/video/av1?utm_source=test"}),
		message.Text("av2 av3 av4 av5"),
	}
	allowed := func(platform string) bool { return platform != "douyin" }
	slots := Slots(factory, chain, allowed)
	items := Select(factory, chain, 5, allowed)
	if len(slots) != 4 || len(items) != 5 {
		t.Fatalf("协同模式应保留禁用平台的位置，独立解析应递补：%v / %v", slots, items)
	}
	for i, slot := range slots {
		if slot.Position != i+2 || slot.Item.Key() != items[i].Key() {
			t.Fatalf("第 %d 个候选位置或作品错误：%v", i+1, slot)
		}
	}
}

func TestSingleBeforeFiltering(t *testing.T) {
	factory := parser.NewFactory()
	for text, want := range map[string]bool{"av1 av1": true, "av1 https://v.douyin.com/demo/": false, "https://v.douyin.com/demo/ av1": false} {
		slots := Slots(factory, message.Chain{message.Text(text)}, func(platform string) bool { return platform == "bilibili" })
		if len(slots) != 1 || slots[0].Single != want {
			t.Fatalf("%s 过滤后误选协议: %v", text, slots)
		}
	}
}

func TestSelectOrdered(t *testing.T) {
	factory := parser.NewFactory()
	chain := message.Chain{
		message.Text("https://v.douyin.com/demo/ av1 https://www.bilibili.com/video/av1?utm_source=test https://x.com/i/status/719944021058060289"),
		native.Extension("onebot11", "onebot11.share", 1, map[string]string{"url": "https://b23.tv/demo123"}), message.Text("av2"),
	}
	allowed := func(platform string) bool { return platform != "douyin" }
	items := Select(factory, chain, 3, allowed)
	if len(items) != 3 || items[0].URL.Path != "/video/av1" || items[1].Platform != "twitter" || items[2].URL.Host != "b23.tv" {
		t.Fatalf("unexpected order: %v", items)
	}
	if one := Select(factory, chain, 1, allowed); len(one) != 1 || one[0].Key() != items[0].Key() {
		t.Fatal("default limit not respected")
	}
}
