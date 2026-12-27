package plugin

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/AlonaBot/AlonaBot/contracts/configschema"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser"
)

func TestParserConfig(t *testing.T) {
	raw, err := projectFiles.ReadFile("plugin_config_schema.json")
	if err != nil {
		t.Fatal(err)
	}
	schema, problems := configschema.Parse(raw)
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	migrated, err := migrateConfig(t.Context(), json.RawMessage(`{"auto_group":false,"delivery":"file","proxy":"fixture","platforms":[{"platform":"douyin","endpoint":"https://example.org","token":"test"},{"platform":"bilibili","token":"other"},{"platform":"douyin","token":"second"},{"platform":"bilibili","token":"backup"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	d := json.NewDecoder(bytes.NewReader(migrated))
	d.UseNumber()
	if err := d.Decode(&doc); err != nil {
		t.Fatal(err)
	}
	schema.Complete(doc)
	if err := schema.Validate(doc); err != nil {
		t.Fatal(err)
	}
	if doc["auto_parse"] != true || doc["delivery"] != "file" || doc["proxy"] != "fixture" || doc["platforms"] != nil || doc["auto_group"] != nil {
		t.Fatal("全局配置迁移异常")
	}
	rows, _ := json.Marshal(doc["parsers"])
	if string(rows) != `[{"douyin":{"endpoint":"https://example.org","token":"test"}},{"bilibili":{"credential":"","endpoint":"","token":"other"}},{"douyin":{"endpoint":"","token":"second"}},{"bilibili":{"credential":"","endpoint":"","token":"backup"}}]` {
		t.Fatalf("解析器迁移异常 %s", rows)
	}
	for _, p := range parser.NewFactory().Parsers() {
		if !(link.Link{Platform: p.Name()}).CanResolve() {
			continue
		}
		doc["parsers"] = []any{map[string]any{p.Name(): map[string]any{}}}
		schema.Complete(doc)
		if _, ok := p.(credentialParser); ok {
			fields := doc["parsers"].([]any)[0].(map[string]any)[p.Name()].(map[string]any)
			if fields["credential"] != "" {
				t.Errorf("%s 缺少凭证字段", p.Name())
			}
		}
		if err := schema.Validate(doc); err != nil {
			t.Errorf("%s: %v", p.Name(), err)
		}
	}
	New()
}

func TestAccountSelection(t *testing.T) {
	p := handler{factory: parser.NewFactory()}
	if got := p.accountStatus(nil); got != "B 站：未填写。" {
		t.Fatalf("可管理平台列表异常 %q", got)
	}
	if p.account("B 站") != p.account("bilibili") || p.account("抖音") != nil || p.account("youtube") != nil {
		t.Fatal("平台别名或凭证能力匹配错误")
	}
}
