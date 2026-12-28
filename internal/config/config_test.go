package config

import (
	"os"
	"testing"

	"github.com/AlonaBot/AlonaBot/contracts/configschema"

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
