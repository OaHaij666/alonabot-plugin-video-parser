package config

import (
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
	doc := map[string]any{}
	schema.Complete(doc)
	if doc["auto_parse"] != true || doc["delivery"] != "video" {
		t.Fatal("默认自动解析和发送方式异常")
	}
	for _, p := range parser.NewFactory().Parsers() {
		if !p.CanResolve() {
			continue
		}
		doc["parsers"] = []any{map[string]any{p.Name(): map[string]any{}}}
		schema.Complete(doc)
		source, ok := schema.OptionsFrom("parsers." + p.Name() + ".route")
		if !ok || source.Source != "alonabot-plugin-video-parser/routes" {
			t.Errorf("%s 缺少网络策略来源", p.Name())
		}
		if _, ok := p.(parser.CredentialParser); ok {
			fields := doc["parsers"].([]any)[0].(map[string]any)[p.Name()].(map[string]any)
			if fields["credential"] != "" {
				t.Errorf("%s 缺少凭证字段", p.Name())
			}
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
