package config

import (
	"context"

	"github.com/AlonaBot/AlonaBot/sdk"
	sdkconfig "github.com/AlonaBot/AlonaBot/sdk/config"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser"
)

// bindCredential 只对声明了凭证字段的平台调用，其他模板没有这个字段。
func bindCredential(row sdkconfig.Template) (string, error) {
	var fields struct{ Credential string }
	if err := row.Bind(&fields); err != nil {
		return "", err
	}
	return fields.Credential, nil
}

// CredentialStatus 只向命令返回平台生成的状态，凭证原文留在配置层。
func (v Values) CredentialStatus(account parser.CredentialParser) (string, error) {
	raw, err := v.credential(account)
	if err != nil {
		return "", err
	}
	return account.CredentialStatus(raw), nil
}

// credential 读取首条匹配的模板，未配置时返回空串。
func (v Values) credential(account parser.CredentialParser) (string, error) {
	for _, row := range v.Parsers {
		if row.Key() == account.Name() {
			return bindCredential(row)
		}
	}
	return "", nil
}

// ClearCredential 报告清除是否已生效。若生效后文件同步失败，同时返回 true 和错误。
func ClearCredential(ctx context.Context, p *sdk.Plugin, account parser.CredentialParser) (bool, error) {
	// 1. 从同一份基础快照读取模板和写入所需的修订号。
	view, revision := p.ConfigSnapshot()
	var cfg Values
	if err := view.Bind(&cfg); err != nil {
		return false, err
	}
	raw, err := cfg.credential(account)
	if err != nil {
		return false, err
	}
	if raw == "" {
		return false, nil
	}

	// 2. Core 按行保留省略的密钥，必须保持模板顺序并显式清空目标凭证。
	list := make([]map[string]any, 0, len(cfg.Parsers))
	for _, row := range cfg.Parsers {
		var service struct{ Endpoint string }
		if err := row.Bind(&service); err != nil {
			return false, err
		}
		fields := map[string]any{endpointKey: service.Endpoint}
		if row.Key() == account.Name() {
			fields[credentialKey] = ""
		}
		list = append(list, map[string]any{row.Key(): fields})
	}
	result, err := p.UpdateConfig(ctx, revision, map[string]any{parsersKey: list})
	return result.Revision != 0, err
}
