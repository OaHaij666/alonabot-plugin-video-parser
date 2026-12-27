// Package session 管理自动解析的会话范围和持久化开关。
package session

import (
	"context"
	"strconv"

	"github.com/AlonaBot/AlonaBot/sdk/kv"
	"github.com/AlonaBot/AlonaBot/sdk/message"
)

const overridePrefix = "auto_parse/"

// Set 保存当前会话的显式选择，后续全局设置变更时仍然生效。
func Set(ctx context.Context, id string, enabled bool) error {
	return kv.Set(ctx, overridePrefix+id, []byte(strconv.FormatBool(enabled)))
}

// Enabled 仅在会话没有覆盖值时使用全局配置。
func Enabled(ctx context.Context, id string, global bool) (bool, error) {
	raw, found, err := kv.Get(ctx, overridePrefix+id)
	if err != nil {
		return false, err
	}
	if !found {
		return global, nil
	}
	return strconv.ParseBool(string(raw))
}

// Allowed 只处理有明确会话和发送者的私聊或群聊，排除机器人自身消息。
func Allowed(e *message.Event) bool {
	return e != nil && e.Session != "" && e.Actor != nil &&
		e.Actor.ExternalUserID != "" && e.Actor.ExternalUserID != e.AccountID &&
		(e.ChatType == message.ChatPrivate || e.ChatType == message.ChatGroup)
}
