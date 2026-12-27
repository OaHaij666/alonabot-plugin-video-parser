// Package autoparse 从会话消息中选取视频链接，按会话开关和任务状态决定是否回发。
//
// [Register] 注册开关命令和消息监听器。每个插件实例独立维护在途任务和发送冷却记录。
package autoparse

import (
	"strconv"

	"github.com/AlonaBot/AlonaBot/sdk"
	"github.com/AlonaBot/AlonaBot/sdk/errcode"
	"github.com/AlonaBot/AlonaBot/sdk/kv"
	"github.com/AlonaBot/AlonaBot/sdk/message"
	"github.com/AlonaBot/AlonaBot/sdk/permission"
	"github.com/AlonaBot/AlonaBot/sdk/rule"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser"
)

type handler struct {
	factory *parser.Factory
	jobs    jobGate
}

// Register 在插件构造期间注册会话开关，只有非命令消息进入链接识别流程。
func Register(plugin *sdk.Plugin, factory *parser.Factory) {
	p := &handler{factory: factory}
	plugin.Command("启用解析").Permission(permission.Admin).Description("在当前会话启用自动解析").Handle(toggle(true))
	plugin.Command("关闭解析").Permission(permission.Admin).Description("在当前会话关闭自动解析").Handle(toggle(false))
	plugin.OnMessage().ID("parse.detect").Priority(-5).Rule(rule.NotCommand()).Handle(p.detect)
}

// toggle 只写当前会话的覆盖值，回复失败时已保存的选择仍然生效。
func toggle(enabled bool) func(*sdk.CommandContext) error {
	return func(c *sdk.CommandContext) error {
		if !chatAllowed(c.Event()) {
			return c.Reply("请在私聊或群聊中使用。")
		}
		if err := kv.Set(c, "auto_parse/"+c.Session(), []byte(strconv.FormatBool(enabled))); err != nil {
			return err
		}
		if enabled {
			return c.Reply("已在当前会话启用自动解析。")
		}
		return c.Reply("已在当前会话关闭自动解析。")
	}
}

// detect 每条消息至多提交一个后台任务，队列已满时静默跳过。
func (p *handler) detect(c *sdk.MessageContext, payload *message.CreatedPayload) error {
	// 1. 排除无关会话和已带媒体的消息，再选取首个可解析链接。
	e := c.Event()
	if !chatAllowed(e) {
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
	item, ok := messageLink(payload.Chain)
	if !ok {
		return nil
	}

	// 2. 优先使用会话开关，未设置时沿用配置。
	override, found, err := kv.Get(c, "auto_parse/"+c.Session())
	if err != nil {
		return err
	}
	enabled := c.Config().Bool("auto_parse")
	if found {
		enabled, err = strconv.ParseBool(string(override))
		if err != nil {
			return err
		}
	}
	if !enabled {
		return nil
	}

	// 3. 将选定的解析器和链接交给后台任务，释放消息回调。
	platform, err := p.factory.GetByName(item.Platform)
	if err != nil {
		return err
	}
	err = c.Continue(func(next *sdk.ContinuationContext) error { return p.process(next, platform, item) })
	if errcode.Of(err) == errcode.ResourceExhausted {
		return nil
	}
	return err
}

func chatAllowed(e *message.Event) bool {
	return e != nil && e.Session != "" && e.Actor != nil &&
		e.Actor.ExternalUserID != "" && e.Actor.ExternalUserID != e.AccountID &&
		(e.ChatType == message.ChatPrivate || e.ChatType == message.ChatGroup)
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
