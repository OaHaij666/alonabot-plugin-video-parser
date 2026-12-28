package plugin_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AlonaBot/AlonaBot/plugintest"
	"github.com/AlonaBot/AlonaBot/sdk"
	"github.com/AlonaBot/AlonaBot/sdk/adapter"
	"github.com/AlonaBot/AlonaBot/sdk/errcode"
	"github.com/AlonaBot/AlonaBot/sdk/message"

	plugin "github.com/OaHaij666/alonabot-plugin-video-parser"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/config"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/task"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

// 只替换下载步骤。媒体字节经真实 Core 上传，再由回环适配器取回。
type localVideo struct{ parser.Parser }

const payload = "fixture-video-bytes"

func (localVideo) Parse(_ context.Context, _ link.Link, dir string, _ video.Options) (video.File, error) {
	path := filepath.Join(dir, "clip.mp4")
	return video.File{Path: path, Info: video.Info{Duration: time.Second}}, os.WriteFile(path, []byte(payload), 0o600)
}

func TestDeliveryRetriesAfterRejectionAndCoolsDownAfterSuccess(t *testing.T) {
	for _, mode := range []string{"video", "file"} {
		t.Run(mode, func(t *testing.T) {
			p := deliveryPlugin(t)
			reject := true
			behavior := plugintest.Behavior{Send: func(_ context.Context, call plugintest.Call) (*message.SendResult, *errcode.Error) {
				if reject {
					reject = false
					return &message.SendResult{
						Status: message.SendRejected, Session: call.To,
						PartResults: []message.PartResult{{SegmentIndexes: []uint32{0}, Status: message.PartRejected}},
					}, nil
				}
				return call.SendResult, nil
			}}
			h := plugintest.New(t).Plugin(p).Operations(behavior).Config(p, `{"delivery":"`+mode+`"}`).Start()
			send := func() plugintest.Result {
				return h.Text(plugintest.Group("room"), plugintest.User{ID: "member"}, "fixture")
			}

			first := send()
			if len(first.Sends) != 2 || len(first.Sends[0].Media) != 1 || first.Sends[1].Text() != "聊天平台未接收该视频。" {
				t.Fatalf("拒收结果 %+v", first)
			}
			retry := send()
			if len(retry.Sends) != 1 || len(retry.Sends[0].Media) != 1 || string(retry.Sends[0].Media[0].Data) != payload {
				t.Fatalf("拒收后重试未送达原媒体 %+v", retry)
			}
			chain := retry.Sends[0].Chain
			if len(chain) != 1 {
				t.Fatalf("预期仅发送媒体，收到 %v", chain)
			}
			if mode == "file" {
				if file, ok := chain[0].(message.FileSegment); !ok || file.Filename != "video.mp4" || file.MIME != "video/mp4" {
					t.Fatalf("附件错误 %v", chain)
				}
			} else if segment, ok := chain[0].(message.VideoSegment); !ok || segment.Duration != time.Second {
				t.Fatalf("视频错误 %v", chain)
			}
			send().RequireReply(t, "该视频正在处理，或刚在这个会话里处理过。")
		})
	}
}

func deliveryPlugin(t *testing.T) *sdk.Plugin {
	t.Helper()
	item, ok := parser.NewFactory().ResolvableURL("https://www.bilibili.com/video/av1")
	if !ok {
		t.Fatal("测试链接未匹配")
	}
	item.Parser = localVideo{item.Parser}
	p := plugin.New()
	var runner task.Runner
	// 用无链接消息单独触发任务，避免生产监听器同时下载。
	p.OnMessage().ID("test.delivery").Handle(func(c *sdk.MessageContext, _ *message.CreatedPayload) error {
		var cfg config.Config
		if err := c.Config().Bind(&cfg); err != nil {
			return err
		}
		return runner.Submit(c, item, cfg)
	})

	return p
}

func TestVideoFallback(t *testing.T) {
	const supported = message.SupportSupported
	const unsupported = message.SupportUnsupported
	for _, tc := range []struct {
		name               string
		video, file        message.SupportStatus
		result, attachment message.SendStatus
		want               string
		cool               bool
	}{
		{"accepted", supported, supported, message.SendAccepted, message.SendAccepted, "v", true},
		{"rejected", supported, supported, message.SendRejected, message.SendAccepted, "vf", true},
		{"unsupported", unsupported, supported, message.SendAccepted, message.SendAccepted, "f", true},
		{"unknown", supported, supported, message.SendUnknown, message.SendAccepted, "vt", true},
		{"file_unknown", supported, message.SupportUnknown, message.SendRejected, message.SendAccepted, "vt", false},
		{"attachment_unknown", supported, supported, message.SendRejected, message.SendUnknown, "vft", true},
		{"both_rejected", supported, supported, message.SendRejected, message.SendRejected, "vft", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := deliveryPlugin(t)
			instance := plugintest.InstanceConfig{
				AdapterID: plugintest.AdapterID, InstanceID: plugintest.InstanceID, AccountID: plugintest.AccountID,
				Descriptor: adapter.Descriptor{Formats: []message.Format{
					{Name: "video", Version: 1, Status: tc.video},
					{Name: "file", Version: 1, Status: tc.file},
				}},
			}
			instance.Behavior.Send = func(_ context.Context, call plugintest.Call) (*message.SendResult, *errcode.Error) {
				status := message.SendAccepted
				switch call.Chain[0].(type) {
				case message.VideoSegment:
					status = tc.result
				case message.FileSegment:
					status = tc.attachment
				}
				if status == message.SendAccepted {
					return call.SendResult, nil
				}
				part := message.PartRejected
				if status == message.SendUnknown {
					part = message.PartUnknown
				}
				return &message.SendResult{Status: status, Session: call.To, PartResults: []message.PartResult{{SegmentIndexes: []uint32{0}, Status: part}}}, nil
			}
			h := plugintest.New(t).Plugin(p).Instance(instance).Config(p, `{"delivery":"video_fallback"}`).Start()
			send := func() plugintest.Result {
				return h.Text(plugintest.Group("room"), plugintest.User{ID: "member"}, "fixture")
			}
			check := func(r plugintest.Result) {
				t.Helper()
				var got string
				for _, s := range r.Sends {
					switch s.Chain[0].(type) {
					case message.VideoSegment:
						got += "v"
					case message.FileSegment:
						got += "f"
					default:
						got += "t"
						continue
					}
					if len(s.Media) != 1 || string(s.Media[0].Data) != payload {
						t.Fatal("媒体与上传内容不符")
					}
				}
				if got != tc.want {
					t.Fatalf("got %s, want %s", got, tc.want)
				}
			}
			check(send())
			if tc.cool {
				send().RequireReply(t, "该视频正在处理，或刚在这个会话里处理过。")
			} else {
				check(send())
			}
		})
	}
}

func TestSummaryRejectionKeepsCooldown(t *testing.T) {
	p := deliveryPlugin(t)
	behavior := plugintest.Behavior{Send: func(_ context.Context, call plugintest.Call) (*message.SendResult, *errcode.Error) {
		if call.Chain.Text() == "时长：1秒" {
			return &message.SendResult{Status: message.SendRejected, Session: call.To, PartResults: []message.PartResult{{SegmentIndexes: []uint32{0}, Status: message.PartRejected}}}, nil
		}
		return call.SendResult, nil
	}}
	h := plugintest.New(t).Plugin(p).Operations(behavior).Config(p, `{"show_summary":true}`).Start()
	send := func() plugintest.Result {
		return h.Text(plugintest.Group("room"), plugintest.User{ID: "member"}, "fixture")
	}
	first := send()
	if len(first.Sends) != 2 || len(first.Sends[0].Media) != 1 || first.Sends[1].Text() != "时长：1秒" {
		t.Fatal("summary did not follow accepted media")
	}
	send().RequireReply(t, "该视频正在处理，或刚在这个会话里处理过。")
}
