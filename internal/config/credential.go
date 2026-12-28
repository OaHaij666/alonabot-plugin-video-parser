package config

import (
	"errors"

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
func (v Config) CredentialStatus(account parser.CredentialParser) (string, error) {
	raw, err := v.credential(account)
	if err != nil {
		return "", err
	}
	return account.CredentialStatus(raw), nil
}

// credential 读取首条匹配的模板，未配置时返回空串。
func (v Config) credential(account parser.CredentialParser) (string, error) {
	for _, row := range v.Parsers {
		if row.Key() == account.Name() {
			return bindCredential(row)
		}
	}
	return "", nil
}

// ClearCredential 在基础配置中清除指定凭证，文件同步失败时仍报告已清除。
func ClearCredential(p *sdk.Plugin, account parser.CredentialParser) (bool, error) {
	var cfg Config
	if err := p.Config().Bind(&cfg); err != nil {
		return false, err
	}
	for i, row := range cfg.Parsers {
		if row.Key() != account.Name() {
			continue
		}
		raw, err := bindCredential(row)
		if err != nil || raw == "" {
			return false, err
		}
		cfg.Parsers[i], err = row.WithString(credentialKey, "")
		if err != nil {
			return false, err
		}
		err = p.UpdateConfig(cfg)
		var syncErr *sdkconfig.SyncError
		return err == nil || errors.As(err, &syncErr), err
	}
	return false, nil
}
