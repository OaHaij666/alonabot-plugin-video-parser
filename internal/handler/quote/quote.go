// Package quote 处理用户引用历史消息发起的补解析。
package quote

import (
	"github.com/AlonaBot/AlonaBot/sdk"
	"github.com/AlonaBot/AlonaBot/sdk/message"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/config"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/session"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/share"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/task"
)

// Register 允许普通成员补解析当前会话中的一条引用，不单独授予平台访问权限。
func Register(plugin *sdk.Plugin, factory *parser.Factory, runner *task.Runner) {
	plugin.Command("解析").Description("引用一条消息，解析其中的视频链接").Handle(func(c *sdk.CommandContext) error {
		// 1. 先检查会话开关，关闭时不向适配器读取历史消息。
		if !session.Allowed(c.Event()) {
			return nil
		}
		var cfg config.Config
		if err := c.Config().Bind(&cfg); err != nil {
			return err
		}
		enabled, err := session.Enabled(c, c.Session(), cfg.AutoParse)
		if err != nil {
			return err
		}
		if !enabled {
			return c.Reply("当前会话已关闭解析。")
		}

		// 2. 由 SDK 校验引用归属并按需读取快照，不使用部分读取结果。
		refs, err := c.GetSegments[message.ReferenceSegment]()
		if err != nil {
			return c.Reply("无法读取引用消息，请直接发送视频链接。")
		}
		if len(refs) != 1 {
			return c.Reply("请引用一条含视频链接的消息发送 /解析。")
		}
		if refs[0].Snapshot == nil {
			return c.Reply("无法读取引用消息，请直接发送视频链接。")
		}

		// 3. 只选取原消息的直接内容，与自动解析共享平台过滤、并发和冷却。
		items := share.Select(factory, refs[0].Snapshot.Chain, cfg.MaxLinks, cfg.Allowed)
		if len(items) == 0 {
			return c.Reply("引用消息中没有可解析的视频链接。")
		}
		return runner.SubmitMany(c, items, cfg)
	})
}
