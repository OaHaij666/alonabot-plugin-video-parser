package plugin_test

import (
	"context"
	"strings"
	"testing"

	"github.com/AlonaBot/AlonaBot/plugintest"
	"github.com/AlonaBot/AlonaBot/sdk"
	"github.com/AlonaBot/AlonaBot/sdk/errcode"
	"github.com/AlonaBot/AlonaBot/sdk/message"

	plugin "github.com/OaHaij666/alonabot-plugin-video-parser"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/config"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/task"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

func TestAdminParserStatus(t *testing.T) {
	p := plugin.New()
	fixture := offlineConfig(t, map[string]any{"max_concurrent": 1, "bilibili_sessdata": "hidden-secret"})
	owner := plugintest.User{ID: "admin"}
	room := plugintest.Group("room")
	h := plugintest.New(t).Plugin(p).Admin(owner.ID).Config(p, fixture).Start()
	for _, cmd := range []string{"/解析状态", "/恢复默认解析"} {
		denied := h.Text(room, plugintest.User{ID: "member"}, cmd)
		if len(denied.Sends) != 0 || len(denied.Diagnostics) != 1 || errcode.Of(denied.Diagnostics[0].Err) != errcode.PermissionDenied {
			t.Fatalf("普通成员不应获准执行 %s", cmd)
		}
	}
	check := func(expected string) {
		t.Helper()
		r := h.Text(room, owner, "/解析状态")
		if len(r.Sends) != 1 {
			t.Fatal("状态命令未返回单条消息")
		}
		text := r.Sends[0].Text()
		for _, part := range []string{
			"自动解析和引用解析：开启（跟随 Profile 或基础配置）", "禁用平台：无", "发送方式：视频消息", "清晰度偏好：自动", "发送上限：40 MiB，600 秒",
			"0/1", "ffmpeg", "ffprobe", "yt-dlp", "heybox：已实现", "bilibili：已实现，" + expected,
		} {
			if !strings.Contains(text, part) {
				t.Fatalf("缺少 %s", part)
			}
		}
		for _, part := range []string{"hidden-secret", "hidden-route", "127.0.0.1", "www.bilibili.com", "private-param"} {
			if strings.Contains(text, part) {
				t.Fatal("状态命令泄漏私有信息")
			}
		}
	}
	check("未测试")
	h.Text(room, owner, "https://www.bilibili.com/video/av1?foo=private-param").RequireReply(t, offlineFailure)
	check("失败")
}

type failedVideo struct{ parser.Parser }

func (failedVideo) Parse(context.Context, link.Link, string, video.Options) (video.File, error) {
	return video.File{}, video.ErrHelper
}

func TestBatchContinuesAfterFailure(t *testing.T) {
	factory := parser.NewFactory()
	first, ok := factory.ResolvableURL("https://www.bilibili.com/video/av1")
	if !ok {
		t.Fatal("invalid fixture")
	}
	second, ok := factory.ResolvableURL("https://www.youtube.com/watch?v=jNQXAC9IVRw")
	if !ok {
		t.Fatal("invalid fixture")
	}
	first.Parser = failedVideo{first.Parser}
	second.Parser = localVideo{second.Parser}
	var runner task.Runner
	p := plugin.New()
	p.OnMessage().ID("test.batch").Handle(func(c *sdk.MessageContext, _ *message.CreatedPayload) error {
		var cfg config.Config
		if err := c.Config().Bind(&cfg); err != nil {
			return err
		}
		return runner.SubmitMany(c, []parser.Match{first, second}, cfg)
	})
	h := plugintest.New(t).Plugin(p).Config(p, `{"max_concurrent":1}`).Start()
	send := func() plugintest.Result {
		return h.Text(plugintest.Group("room"), plugintest.User{ID: "member"}, "fixture")
	}
	r := send()
	if len(r.Sends) != 2 || r.Sends[0].Text() != "服务器缺少所需的视频处理工具。" || len(r.Sends[1].Media) != 1 {
		t.Fatal("首项失败后未按顺序继续处理")
	}
	running, latest := runner.Snapshot()
	if running != 0 || len(latest) != 2 || latest["bilibili"].Success || !latest["youtube"].Success {
		t.Fatal("批次状态未正确释放或记录")
	}
	r = send()
	if len(r.Sends) != 2 || r.Sends[0].Text() != "服务器缺少所需的视频处理工具。" || r.Sends[1].Text() != "该视频正在处理，或刚在这个会话里处理过。" {
		t.Fatal("两条链接应分别应用冷却策略")
	}
}
