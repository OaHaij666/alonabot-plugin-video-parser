// Package listener 筛选入站消息并提取首个可解析链接。
package listener

import (
	"github.com/AlonaBot/AlonaBot/sdk"
	"github.com/AlonaBot/AlonaBot/sdk/message"
	"github.com/AlonaBot/AlonaBot/sdk/rule"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/config"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/session"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/share"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/task"
)

const (
	routeID       = "parse.detect"
	routePriority = -5
)

// Register 每个插件实例共用一个任务队列，仅监听非命令消息。
func Register(plugin *sdk.Plugin, factory *parser.Factory) {
	var runner task.Runner
	plugin.OnMessage().ID(routeID).Priority(routePriority).Rule(rule.NotCommand()).Handle(func(c *sdk.MessageContext, payload *message.CreatedPayload) error {
		// 1. 排除无关会话和已带媒体的消息，再选取首个可解析链接。
		e := c.Event()
		if !session.Allowed(e) {
			return nil
		}
		if e.ChatType == message.ChatGroup && !groupTrigger(payload.Chain, e.AccountID) {
			return nil
		}
		for _, segment := range payload.Chain {
			switch segment.(type) {
			case message.VideoSegment, message.FileSegment, message.ForwardSegment:
				return nil
			}
		}
		item, ok := share.Find(factory, payload.Chain)
		if !ok {
			return nil
		}

		// 2. 绑定当前会话的有效配置，再应用会话开关。
		var cfg config.Config
		if err := c.Config().Bind(&cfg); err != nil {
			return err
		}
		enabled, err := session.Enabled(c, c.Session(), cfg.AutoParse)
		if err != nil || !enabled {
			return err
		}
		return runner.Submit(c, item, cfg)
	})
}

// groupTrigger 放行没有提及任何人的消息，以及明确提及当前机器人的消息。
func groupTrigger(chain message.Chain, account string) bool {
	autoGroup := true
	for _, segment := range chain {
		if mention, ok := segment.(message.MentionSegment); ok {
			if account != "" && mention.ExternalUserID == account {
				return true
			}
			autoGroup = false
		}
	}
	return autoGroup
}
