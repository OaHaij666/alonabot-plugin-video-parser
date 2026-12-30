package config

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/AlonaBot/AlonaBot/contracts/configschema"
	"github.com/AlonaBot/AlonaBot/sdk/options"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser"
)

func TestParserConfig(t *testing.T) {
	raw, err := os.ReadFile("../../plugin_config_schema.json")
	if err != nil {
		t.Fatal(err)
	}
	schema, problems := configschema.Parse(raw)
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	type field struct {
		Condition        map[string]any
		Templates, Items map[string]field
	}
	var declared map[string]field
	if err := json.Unmarshal(raw, &declared); err != nil {
		t.Fatal(err)
	}
	if declared["max_input_mib"].Condition["compress_oversize"] != true ||
		declared["heybox_browser_path"].Condition["heybox_disable_browser"] != false ||
		declared["parsers"].Templates["heybox"].Items["browser_path"].Condition["disable_browser"] != false {
		t.Error("压缩输入上限和浏览器路径应仅在对应功能开启时显示")
	}
	doc := map[string]any{}
	schema.Complete(doc)
	if doc["auto_parse"] != true || doc["delivery"] != "video" {
		t.Fatal("默认自动解析和发送方式异常")
	}
	if doc["disable_coordination"] != false || doc["max_links"] != json.Number("1") {
		t.Fatal("默认应允许协同且本机只解析一个作品")
	}
	if doc["quality"] != "auto" || doc["compress_oversize"] != false {
		t.Fatal("default quality or compression changed")
	}
	base, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]any{
		"auto_parse": false, "delivery": "file", "max_size_mib": 50, "max_duration_seconds": 300,
		"timeout_seconds": 60, "dedup_seconds": 0, "max_concurrent": 3,
		"max_links": 5, "disable_coordination": true,
	} {
		old := doc[key]
		doc[key] = value
		next, err := json.Marshal(doc)
		doc[key] = old
		if err != nil {
			t.Fatal(err)
		}
		if mode, _, err := schema.Changes(base, next); err != nil || mode != configschema.ReloadHot {
			t.Errorf("%s 应支持热更新，得到 %s，错误：%v", key, mode, err)
		}
	}
	effective, err := schema.ApplyProfile(base, map[string]json.RawMessage{"quality": json.RawMessage(`"720"`), "delivery": json.RawMessage(`"video_fallback"`)})
	if err != nil {
		t.Fatal(err)
	}
	var fields struct{ Quality, Delivery string }
	if json.Unmarshal(effective, &fields) != nil || fields.Quality != "720" || fields.Delivery != "video_fallback" {
		t.Fatal("profile preferences lost")
	}
	if doc["bilibili_sessdata"] != "" {
		t.Fatal("B 站应默认使用游客")
	}
	for key, raw := range map[string]string{"compress_oversize": "true", "max_input_mib": "200", "bilibili_sessdata": `"fixture"`} {
		if schema.ValidateProfileValue(key, json.RawMessage(raw)) == nil {
			t.Fatalf("profile can change %s", key)
		}
	}
	for _, p := range parser.NewFactory().Parsers() {
		doc["parsers"] = []any{map[string]any{p.Name(): map[string]any{}}}
		schema.Complete(doc)
		source, ok := schema.OptionsFrom("parsers." + p.Name() + ".route")
		if !ok || source.Source != "alonabot-plugin-video-parser/routes" {
			t.Errorf("%s 缺少网络策略来源", p.Name())
		}
		if err := schema.Validate(doc); err != nil {
			t.Errorf("%s: %v", p.Name(), err)
		}
	}
}

func TestRouteOptions(t *testing.T) {
	routes := routeTable{directRoute: {DNS: "system"}, "海外": {Proxy: "http://private.example"}}
	page := routes.page(options.Query{Limit: 1})
	if !page.More || len(page.Options) != 1 || page.Options[0].Value != directRoute {
		t.Fatal("默认路线未排在首页首项")
	}
	for _, q := range []options.Query{{Search: "海"}, {Search: "直连", Values: []string{"海外"}}} {
		page := routes.page(q)
		if page.More || len(page.Options) != 1 || page.Options[0] != (options.Option{Value: "海外", Label: "海外"}) {
			t.Fatal("选项应只包含匹配的模板名")
		}
	}
}
