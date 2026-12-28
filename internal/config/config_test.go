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
	doc := map[string]any{}
	schema.Complete(doc)
	if doc["auto_parse"] != true || doc["delivery"] != "video" {
		t.Fatal("默认自动解析和发送方式异常")
	}
	if doc["quality"] != "auto" || doc["compress_oversize"] != false {
		t.Fatal("default quality or compression changed")
	}
	base, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	effective, err := schema.ApplyProfile(base, map[string]json.RawMessage{"quality": json.RawMessage(`"720"`), "delivery": json.RawMessage(`"video_fallback"`)})
	if err != nil {
		t.Fatal(err)
	}
	var fields struct{ Quality, Delivery string }
	if json.Unmarshal(effective, &fields) != nil || fields.Quality != "720" || fields.Delivery != "video_fallback" {
		t.Fatal("profile preferences lost")
	}
	for key, raw := range map[string]string{"compress_oversize": "true", "max_input_mib": "200"} {
		if schema.ValidateProfileValue(key, json.RawMessage(raw)) == nil {
			t.Fatalf("profile can change %s", key)
		}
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
