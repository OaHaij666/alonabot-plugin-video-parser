package plugin

import (
	"strconv"

	"github.com/AlonaBot/AlonaBot/sdk"
	"github.com/AlonaBot/AlonaBot/sdk/errcode"
	"github.com/AlonaBot/AlonaBot/sdk/kv"
	"github.com/AlonaBot/AlonaBot/sdk/message"
)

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

func (p *handler) detect(c *sdk.MessageContext, payload *message.CreatedPayload) error {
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
