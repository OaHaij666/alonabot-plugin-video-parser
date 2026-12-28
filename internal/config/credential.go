package config

import (
	"errors"

	"github.com/AlonaBot/AlonaBot/sdk"
	sdkconfig "github.com/AlonaBot/AlonaBot/sdk/config"
)

const biliSessionKey = "bilibili_sessdata"

// BilibiliSession 只供 B 站登录管理和管理员私聊的原生解析使用。
func BilibiliSession(view sdkconfig.Config) string { return view.String(biliSessionKey) }

// SaveBilibiliSession 只更新基础配置中的一个密钥字段；空串表示退出。
// 返回值为 true 表示运行中的配置已更新，即使文件同步未完成。
func SaveBilibiliSession(p *sdk.Plugin, value string) (bool, error) {
	err := p.UpdateConfig(map[string]any{biliSessionKey: value})
	var syncErr *sdkconfig.SyncError
	return err == nil || errors.As(err, &syncErr), err
}
