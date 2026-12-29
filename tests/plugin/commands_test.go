package plugin_test

import (
	"strings"
	"testing"

	"github.com/AlonaBot/AlonaBot/plugintest"
	"github.com/AlonaBot/AlonaBot/sdk/errcode"

	plugin "github.com/OaHaij666/alonabot-plugin-video-parser"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/config"
)

func TestAdminPermissionsAndCredentialRemoval(t *testing.T) {
	const fixture = `{"bilibili_sessdata":"SESSDATA=session-fixture","networks":[{"route":{"name":"海外","dns":"cloudflare","proxy":"http://user:fixture@localhost:7890"}}],"parsers":[
  {"douyin":{"route":"海外","endpoint":"https://example.org","token":"first"}},
  {"bilibili":{}},
  {"douyin":{"endpoint":"https://example.net","token":"second"}}
 ]}`
	admin := plugintest.User{ID: "owner"}
	user := plugintest.User{ID: "member"}
	group := plugintest.Group("room")
	private := plugintest.Private(admin.ID)
	p := plugin.New()
	h := plugintest.New(t).Plugin(p).Admin(admin.ID).Config(p, fixture).Start()
	for _, cmd := range []string{"/关闭解析", "/启用解析", "/解析器登录", "/解析器登录 B站 扫码", "/解析器登录 B站 验证", "/解析器退出 B站"} {
		result := h.Text(plugintest.Private(user.ID), user, cmd)
		if len(result.Sends) != 0 || len(result.Diagnostics) != 1 || errcode.Of(result.Diagnostics[0].Err) != errcode.PermissionDenied {
			t.Fatalf("%s 未按预期拒绝普通成员，诊断 %v", cmd, result.Diagnostics)
		}
	}

	h.Text(group, admin, "/解析器登录 B站 扫码").RequireReply(t, "请私聊机器人使用解析器登录。")
	h.Text(group, admin, "/解析器登录 B站 验证").RequireReply(t, "请私聊机器人使用解析器登录。")
	h.Text(group, admin, "/解析器退出 B站").RequireReply(t, "请私聊机器人使用解析器退出。")
	h.Text(private, admin, "/解析器登录").RequireReply(t, "B 站：已保存 SESSDATA，未实时验证。")
	h.Text(private, admin, "/解析器登录 B站 扫码").RequireReply(t, "已保存 B 站 SESSDATA；更换登录前请先使用 /解析器退出 B站。")
	h.Text(private, admin, "/解析器登录 抖音").RequireReply(t, "该平台暂不支持登录。")
	h.Text(private, admin, "/解析器退出 B站").RequireReply(t, "已清除 B 站 SESSDATA，恢复游客模式。")
	h.Text(private, admin, "/解析器登录").RequireReply(t, "B 站：游客模式。")
	if config.BilibiliSession(p.Config()) != "" {
		t.Fatal("凭证退出后仍可读到密钥")
	}

	// 退出后两条同名服务都应留在原位。
	var cfg config.Config
	if err := p.Config().Bind(&cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Parsers) != 3 || cfg.Parsers[1].Key() != "bilibili" || cfg.Parsers[2].Key() != "douyin" {
		t.Fatal("退出改变了模板列表顺序")
	}
	var backup struct{ Endpoint, Token string }
	if err := cfg.Parsers[2].Bind(&backup); err != nil {
		t.Fatal(err)
	}
	if backup.Endpoint != "https://example.net" || backup.Token != "second" {
		t.Fatal("重复模板的服务配置丢失")
	}
	opts, err := cfg.Options("douyin")
	if err != nil {
		t.Fatal(err)
	}
	if opts.Network.DNS != "cloudflare" || opts.Network.Proxy != "http://user:fixture@localhost:7890" {
		t.Fatal("退出改变了平台的网络策略或代理凭证")
	}
	if opts.Endpoint != "https://example.org" || opts.Token != "first" {
		t.Fatal("退出影响了其他解析器的服务配置")
	}
}

func TestHiddenSettingsAndRejectedUpdates(t *testing.T) {
	const fixture = `{"compress_oversize":true,"max_input_mib":150,"networks":[{"route":{"name":"a","dns":"google"}}]}`
	p := plugin.New()
	plugintest.New(t).Plugin(p).Config(p, fixture).Start()
	// 隐藏的浏览器路径应保留，只有启用浏览器时才要求绝对路径。
	if err := p.UpdateConfig(map[string]any{
		"compress_oversize": false,
		"parsers":           []any{map[string]any{"heybox": map[string]any{"disable_browser": true, "browser_path": "relative/chrome"}}},
	}); err != nil {
		t.Fatal(err)
	}
	check := func() {
		t.Helper()
		v := p.Config()
		routes, rows := v.TemplateList("networks"), v.TemplateList("parsers")
		if v.Bool("compress_oversize") || v.Int("max_input_mib") != 150 || len(routes) != 1 || routes[0].String("dns") != "google" ||
			len(rows) != 1 || rows[0].Key() != "heybox" || !rows[0].Bool("disable_browser") || rows[0].String("browser_path") != "relative/chrome" {
			t.Fatal("隐藏字段丢失或旧配置被覆盖")
		}
	}
	check()
	for _, tc := range []struct {
		field, kind string
		values      map[string]any
	}{
		{"networks", "route", map[string]any{"name": "a", "proxy": "socks5://user:fixture-secret@localhost:7890"}},
		{"parsers", "douyin", map[string]any{"endpoint": "http://example.org/fixture-secret", "token": "fixture-secret"}},
		{"parsers", "heybox", map[string]any{"disable_browser": false, "browser_path": "relative/fixture-secret"}},
	} {
		err := p.UpdateConfig(map[string]any{tc.field: []any{map[string]any{tc.kind: tc.values}}})
		if err == nil {
			t.Errorf("%s 未拒绝无效配置", tc.kind)
			continue
		}
		if strings.Contains(err.Error(), "fixture-secret") {
			t.Errorf("%s 错误回显了敏感内容", tc.kind)
		}
		check()
	}
}

func TestPlatformNetworkSnapshot(t *testing.T) {
	const fixture = `{"networks":[
      {"route":{"name":"a","dns":"google","proxy":"http://localhost:7890"}},
      {"route":{"name":"b","dns":"cloudflare"}}],
      "parsers":[{"youtube":{"route":"a"}},{"twitter":{"route":"b"}}]}`
	p := plugin.New()
	plugintest.New(t).Plugin(p).Config(p, fixture).Start()
	var cfg config.Config
	if err := p.Config().Bind(&cfg); err != nil {
		t.Fatal(err)
	}
	first, err := cfg.Options("youtube")
	if err != nil {
		t.Fatal(err)
	}
	for platform, dns := range map[string]string{"twitter": "cloudflare", "weibo": "system"} {
		opts, err := cfg.Options(platform)
		if err != nil || opts.Network.Proxy != "" || opts.Network.DNS != dns {
			t.Fatalf("%s 意外使用其他平台的网络策略: %v", platform, err)
		}
	}
	cfg.Networks[0], err = cfg.Networks[0].WithString("dns", "system")
	if err != nil {
		t.Fatal(err)
	}
	if err := p.UpdateConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if err := p.Config().Bind(&cfg); err != nil {
		t.Fatal(err)
	}
	next, err := cfg.Options("youtube")
	if err != nil || first.Network.DNS != "google" || next.Network.DNS != "system" || first.Network.Proxy != "http://localhost:7890" || next.Network.Proxy != first.Network.Proxy {
		t.Fatal("任务未固定提交时的网络策略")
	}
	cfg.Networks = cfg.Networks[1:]
	if _, err := cfg.Options("youtube"); err == nil {
		t.Fatal("失效引用不得回退直连")
	}
	original := cfg.Networks[0]
	cfg.Networks[0], err = original.WithString("name", "直连（系统 DNS）")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.Options("weibo"); err == nil {
		t.Fatal("自定义模板不得与内置直连显示同名")
	}
	cfg.Networks[0] = original
	cfg.Networks = append(cfg.Networks, cfg.Networks[0])
	if _, err := cfg.Options("twitter"); err == nil {
		t.Fatal("应拒绝重复模板名")
	}
}
