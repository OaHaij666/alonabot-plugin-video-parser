package coordination

import (
	"context"
	"encoding/json"
	"strconv"

	"github.com/AlonaBot/AlonaBot/sdk"
	"github.com/AlonaBot/AlonaBot/sdk/errcode"
	"github.com/AlonaBot/AlonaBot/sdk/message"
)

const (
	reactionVersion  = 1
	getReactionUsers = "onebot11.get_reaction_users"
	addReaction      = "onebot11.add_reaction"
	removeReaction   = "onebot11.remove_reaction"
)

// Reactions 只操作当前 OneBot 群消息，不能在后台回调结束后复用。
type Reactions struct {
	messageID string
	call      func(string, uint32, any) (json.RawMessage, error)
}

// NewReactions 固定当前适配器实例，在首次写入前检查查询、添加和撤销能力。
func NewReactions(c *sdk.ContinuationContext) (*Reactions, error) {
	// 1. 使用 OneBot 消息编号，不使用 Core 消息句柄。
	e := c.Event()
	if e == nil || e.AdapterID != "onebot11" || e.ChatType != message.ChatGroup {
		return nil, errcode.Unsupported.New("表情协同仅支持 OneBot 群消息")
	}
	if e.Message == nil || e.Message.PlatformMessageID == "" {
		return nil, errcode.FailedPrecondition.New("缺少 OneBot 原消息编号")
	}

	// 2. 旧适配器可能只提供添加动作，不能据此判断支持协同。
	client, err := c.Adapter()
	if err != nil {
		return nil, err
	}
	catalog, err := client.Discover()
	if err != nil {
		return nil, err
	}
	for _, name := range []string{getReactionUsers, addReaction, removeReaction} {
		action, ok := catalog.Action(name, reactionVersion)
		if !ok || action.Status == message.SupportUnsupported || action.Availability == message.SupportUnsupported {
			return nil, errcode.Unsupported.New("当前实例不支持群表情动作：" + name)
		}
	}
	return &Reactions{messageID: e.Message.PlatformMessageID, call: client.Call}, nil
}

// invoke 在发起动作前检查取消；SDK 在途调用使用绑定的回调上下文，不重试写入。
func (r *Reactions) invoke(ctx context.Context, action string, emoji int) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if emoji < 0 {
		return nil, errcode.InvalidArgument.New("OneBot 表情编号不能为负数")
	}
	return r.call(action, reactionVersion, map[string]string{
		"message_id": r.messageID,
		"emoji_id":   strconv.Itoa(emoji),
	})
}

// Users 返回平台报告的参与账号。仅显式空列表表示无人回应；平台缓存和静默截断无法检测。
func (r *Reactions) Users(ctx context.Context, emoji int) ([]string, error) {
	raw, err := r.invoke(ctx, getReactionUsers, emoji)
	if err != nil {
		return nil, err
	}
	var result struct {
		Users []struct {
			ID string `json:"user_id"`
		} `json:"emoji_like_list"`
	}
	if json.Unmarshal(raw, &result) != nil || result.Users == nil {
		return nil, errcode.Unavailable.New("OneBot 表情参与者列表无效")
	}
	ids := make([]string, len(result.Users))
	for i, user := range result.Users {
		id, err := strconv.ParseUint(user.ID, 10, 64)
		if err != nil || id == 0 {
			return nil, errcode.Unavailable.New("OneBot 表情参与者账号无效")
		}
		ids[i] = strconv.FormatUint(id, 10)
	}
	return ids, nil
}

// Add 添加当前账号的表情；由适配器核验回执，包括 SnowLuma 的空成功回执。
func (r *Reactions) Add(ctx context.Context, emoji int) error {
	_, err := r.invoke(ctx, addReaction, emoji)
	return err
}

// Remove 只撤销当前账号在原消息上的指定表情。
func (r *Reactions) Remove(ctx context.Context, emoji int) error {
	_, err := r.invoke(ctx, removeReaction, emoji)
	return err
}
