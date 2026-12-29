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

// Reset 删除当前会话的显式选择，使后续消息重新跟随 Profile 或基础配置。
func Reset(ctx context.Context, id string) error {
	return kv.Delete(ctx, overridePrefix+id)
}

// Enabled 返回自动解析和引用补解析共用的会话开关。
func Enabled(ctx context.Context, id string, inherited bool) (bool, error) {
	enabled, _, err := Resolve(ctx, id, inherited)
	return enabled, err
}

// Resolve 在同一次读取中取得生效开关及其来源，inherited 为已应用 Profile 的配置值。
func Resolve(ctx context.Context, id string, inherited bool) (enabled, overridden bool, err error) {
	raw, found, err := kv.Get(ctx, overridePrefix+id)
	if err != nil {
		return false, false, err
	}
	if !found {
		return inherited, false, nil
	}
	enabled, err = strconv.ParseBool(string(raw))
	return enabled, true, err
}

// Allowed 只处理有明确会话和发送者的私聊或群聊，排除机器人自身消息。
func Allowed(e *message.Event) bool {
	return e != nil && e.Session != "" && e.Actor != nil &&
		e.Actor.ExternalUserID != "" && e.Actor.ExternalUserID != e.AccountID &&
		(e.ChatType == message.ChatPrivate || e.ChatType == message.ChatGroup)
}
