package plugin_test

import (
	"testing"

	"github.com/AlonaBot/AlonaBot/plugintest"
	"github.com/AlonaBot/AlonaBot/sdk/message"

	plugin "github.com/OaHaij666/alonabot-plugin-video-parser"
)

// 无效代理让解析在联网前返回确定的错误，可观察消息是否真正进入后台任务。
func TestAutoParseRespectsSessionAndMessageFilters(t *testing.T) {
	const url = "https://www.bilibili.com/video/av1"
	const failure = "配置的解析服务无法处理此链接。"
	admin := plugintest.User{ID: "owner"}
	member := plugintest.User{ID: "member"}
	group := plugintest.Group("room")
	p := plugin.New()
	h := plugintest.New(t).Plugin(p).Admin(admin.ID).Config(p, `{"networks":[{"route":{"name":"offline","proxy":"invalid"}}],"parsers":[{"bilibili":{"route":"offline"}}]}`).Start()
	h.Text(group, member, url).RequireReply(t, failure)
	quote := message.Quote(message.Ref(message.SID(plugintest.InstanceID, message.ChatGroup, "room", ""), "42"))
	quote.Snapshot = &message.ForwardItem{Chain: message.Chain{message.Text(url)}}
	parse := func() plugintest.Result {
		return h.Message(group, member, message.Chain{quote, message.Text("/解析")})
	}
	parse().RequireReply(t, failure)
	h.Text(group, member, "/解析").RequireReply(t, "请引用一条含视频链接的消息发送 /解析。")
	quote.Snapshot.Chain = message.Chain{message.Text("无链接")}
	parse().RequireReply(t, "引用消息中没有可解析的视频链接。")
	quote.Snapshot = nil
	parse().RequireReply(t, "无法读取引用消息，请直接发送视频链接。")
	h.Text(group, admin, "/关闭解析").RequireReply(t, "已在当前会话关闭自动解析。")
	parse().RequireReply(t, "当前会话已关闭解析。")
	requireQuiet(t, h.Text(group, member, url))
	h.Text(plugintest.Private(member.ID), member, url).RequireReply(t, failure)
	h.Text(group, admin, "/启用解析").RequireReply(t, "已在当前会话启用自动解析。")
	requireQuiet(t, h.Text(group, member, "https://www.xiaohongshu.com/explore/abc123"))
	source := h.Fixture(plugintest.InstanceID, "clip", plugintest.Media{Data: []byte("video"), MIME: "video/mp4"})
	requireQuiet(t, h.Message(group, member, message.Chain{message.Video(source), message.Text(url)}))
	requireQuiet(t, h.Message(group, member, message.Chain{message.Mention("someone"), message.Text(url)}))
	h.Message(group, member, message.Chain{message.Mention(plugintest.AccountID), message.Text(url)}).RequireReply(t, failure)
}

func TestSessionCanEnableAutoParseWhenGloballyDisabled(t *testing.T) {
	p := plugin.New()
	admin := plugintest.User{ID: "owner"}
	h := plugintest.New(t).Plugin(p).Admin(admin.ID).Config(p, `{"auto_parse":false,"networks":[{"route":{"name":"offline","proxy":"invalid"}}],"parsers":[{"bilibili":{"route":"offline"}}]}`).Start()
	group := plugintest.Group("room")
	requireQuiet(t, h.Text(group, admin, "av1"))
	h.Text(group, admin, "/启用解析").RequireReply(t, "已在当前会话启用自动解析。")
	h.Text(group, admin, "av1").RequireReply(t, "配置的解析服务无法处理此链接。")
	requireQuiet(t, h.Text(plugintest.Group("other"), admin, "av1"))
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
