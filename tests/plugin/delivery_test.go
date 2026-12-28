package plugin_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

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
