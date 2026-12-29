package plugin_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/AlonaBot/AlonaBot/plugintest"
	"github.com/AlonaBot/AlonaBot/sdk/message"

	plugin "github.com/OaHaij666/alonabot-plugin-video-parser"
)

// offlineConfig 将样例平台的加密 DNS 和媒体请求都交给只拒绝、不转发的回环代理。
// 隔离 PATH，确保本机是否安装 yt-dlp 不影响失败提示。
func offlineConfig(t *testing.T, cfg map[string]any) string {
	t.Helper()
	t.Setenv("PATH", filepath.Join(runtime.GOROOT(), "bin"))
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	t.Cleanup(proxy.Close)
	cfg["networks"] = []any{map[string]any{"route": map[string]string{
		"name": "hidden-route", "proxy": proxy.URL, "dns": "google",
	}}}
	var rows []map[string]any
	for _, platform := range []string{"bilibili", "douyin", "xhs"} {
		rows = append(rows, map[string]any{platform: map[string]string{"route": "hidden-route"}})
	}
	cfg["parsers"] = rows
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

const offlineFailure = "服务器缺少所需的视频处理工具。"

func TestAutoParseRespectsSessionAndMessageFilters(t *testing.T) {
	const url = "https://www.bilibili.com/video/av1"
	admin := plugintest.User{ID: "owner"}
	member := plugintest.User{ID: "member"}
	group := plugintest.Group("room")
	p := plugin.New()
	h := plugintest.New(t).Plugin(p).Admin(admin.ID).Config(p, offlineConfig(t, map[string]any{})).Start()
	h.Text(group, member, url).RequireReply(t, offlineFailure)
	quote := message.Quote(message.Ref(message.SID(plugintest.InstanceID, message.ChatGroup, "room", ""), "42"))
	quote.Snapshot = &message.ForwardItem{Chain: message.Chain{message.Text(url)}}
	parse := func() plugintest.Result {
		return h.Message(group, member, message.Chain{quote, message.Text("/解析")})
	}
	parse().RequireReply(t, offlineFailure)
	h.Text(group, member, "/解析").RequireReply(t, "请引用一条含视频链接的消息发送 /解析。")
	quote.Snapshot.Chain = message.Chain{message.Text("无链接")}
	parse().RequireReply(t, "引用消息中没有可解析的视频链接。")
	quote.Snapshot = nil
	parse().RequireReply(t, "无法读取引用消息，请直接发送视频链接。")
	h.Text(group, admin, "/关闭解析").RequireReply(t, "已在当前会话关闭自动解析。")
	parse().RequireReply(t, "当前会话已关闭解析。")
	requireQuiet(t, h.Text(group, member, url))
	h.Text(plugintest.Private(member.ID), member, url).RequireReply(t, offlineFailure)
	h.Text(group, admin, "/启用解析").RequireReply(t, "已在当前会话启用自动解析。")
	requireQuiet(t, h.Text(group, member, "https://www.xiaohongshu.com/explore/abc123"))
	source := h.Fixture(plugintest.InstanceID, "clip", plugintest.Media{Data: []byte("video"), MIME: "video/mp4"})
	requireQuiet(t, h.Message(group, member, message.Chain{message.Video(source), message.Text(url)}))
	requireQuiet(t, h.Message(group, member, message.Chain{message.Mention("someone"), message.Text(url)}))
	h.Message(group, member, message.Chain{message.Mention(plugintest.AccountID), message.Text(url)}).RequireReply(t, offlineFailure)
}

func TestSessionCanEnableAutoParseWhenGloballyDisabled(t *testing.T) {
	p := plugin.New()
	admin := plugintest.User{ID: "owner"}
	h := plugintest.New(t).Plugin(p).Admin(admin.ID).Config(p, offlineConfig(t, map[string]any{"auto_parse": false})).Start()
	group := plugintest.Group("room")
	requireQuiet(t, h.Text(group, admin, "av1"))
	h.Text(group, admin, "/启用解析").RequireReply(t, "已在当前会话启用自动解析。")
	h.Text(group, admin, "av1").RequireReply(t, offlineFailure)
	requireQuiet(t, h.Text(plugintest.Group("other"), admin, "av1"))
	for range 2 {
		h.Text(group, admin, "/恢复默认解析").RequireReply(t, "当前会话的解析开关已恢复跟随 Profile 或基础配置。")
		requireQuiet(t, h.Text(group, admin, "av1"))
	}
}

func requireQuiet(t *testing.T, result plugintest.Result) {
	t.Helper()
	if len(result.Sends) != 0 || len(result.Diagnostics) != 0 || len(result.Outcomes) == 0 {
		t.Fatalf("预期已处理消息且无回复，实际结果 %+v", result)
	}
	for _, outcome := range result.Outcomes {
		if outcome.Err != nil {
			t.Fatal(outcome.Err)
		}
	}
}
