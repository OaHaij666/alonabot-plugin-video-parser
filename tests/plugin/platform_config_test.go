package plugin_test

import (
	"testing"

	"github.com/AlonaBot/AlonaBot/plugintest"

	plugin "github.com/OaHaij666/alonabot-plugin-video-parser"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/config"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

func TestPlatformBindings(t *testing.T) {
	const fixture = `{
		"networks":[{"route":{"name":"shared","platforms":["youtube","twitter"],"dns":"google"}}],
		"heybox_disable_browser":true,
		"resolvers":[
			{"service":{"platforms":["youtube","weibo"],"endpoint":"https://a.example.org","token":"a"}},
			{"service":{"platforms":["youtube"],"endpoint":"https://b.example.org","token":"b"}},
			{"service":{"platforms":["youtube"],"endpoint":"https://c.example.org"}},
			{"service":{"platforms":["youtube"],"endpoint":"https://d.example.org"}}
		],
		"parsers":[{"douyin":{"route":"shared"}},{"douyin":{"endpoint":"https://legacy.example.org","token":"legacy"}}]
	}`
	p := plugin.New()
	plugintest.New(t).Plugin(p).Config(p, fixture).Start()
	options := func(platform string) video.Options {
		t.Helper()
		var cfg config.Config
		if err := p.Config().Bind(&cfg); err != nil {
			t.Fatal(err)
		}
		opts, err := cfg.Options(platform)
		if err != nil {
			t.Fatal(err)
		}
		return opts
	}
	before := options("youtube")
	if before.Network.DNS != "google" || before.Endpoint != "https://a.example.org" || before.Token != "a" || len(before.Backups) != 0 || options("douyin").Endpoint != "" {
		t.Fatal("默认只能使用首行服务")
	}
	if x, w := options("twitter"), options("weibo"); x.Network.DNS != "google" || x.Endpoint != "" || w.Network.DNS != "system" || w.Token != "a" || !options("heybox").DisableBrowser {
		t.Fatal("网络、外部服务与平台设置未独立绑定")
	}
	if err := p.UpdateConfig(map[string]any{"resolver_fallback": true, "max_size_mib": 12}); err != nil {
		t.Fatal(err)
	}
	after := options("youtube")
	if before.Limits.Bytes != 40<<20 || after.Limits.Bytes != 12<<20 || len(after.Backups) != 2 || after.Backups[0] != (video.Resolver{Endpoint: "https://b.example.org", Token: "b"}) || after.Backups[1] != (video.Resolver{Endpoint: "https://c.example.org"}) {
		t.Fatal("热更新改变了原快照、回退顺序或行级令牌")
	}
	if legacy := options("douyin"); legacy.Token != "legacy" || legacy.Network.DNS != "google" {
		t.Fatal("旧版首行出口或非空服务顺序发生变化")
	}
	for _, update := range []map[string]any{
		{"networks": []any{map[string]any{"route": map[string]any{"name": "shared", "platforms": []string{"youtube"}}}, map[string]any{"route": map[string]any{"name": "other", "platforms": []string{"youtube"}}}}},
		{"parsers": []any{map[string]any{"youtube": map[string]any{"endpoint": "https://legacy.example.org"}}}},
		{"heybox_disable_browser": false, "heybox_browser_path": "relative/path"},
	} {
		if err := p.UpdateConfig(update); err == nil {
			t.Fatal("应拒绝绑定冲突或相对浏览器路径")
		}
		if options("youtube").Network.DNS != "google" || options("douyin").Token != "legacy" || !options("heybox").DisableBrowser {
			t.Fatal("拒绝更新后未保留原配置")
		}
	}
}
