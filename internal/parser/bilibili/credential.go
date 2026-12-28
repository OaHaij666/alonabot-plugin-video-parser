package bilibili

import (
	"encoding/json"
	"errors"
	"strings"
)

// DisplayName 返回私聊命令中显示的平台名。
func (*Parser) DisplayName() string { return "B 站" }

// ValidateCredential 允许留空，只在本地检查客户端令牌 JSON 的结构。
func (*Parser) ValidateCredential(raw string) error {
	if raw == "" {
		return nil
	}
	var token struct {
		AccessToken string `json:"access_token"`
	}
	if json.Unmarshal([]byte(raw), &token) != nil || strings.TrimSpace(token.AccessToken) == "" {
		return errors.New("请填写包含 access_token 的 B 站用户客户端令牌 JSON")
	}
	return nil
}

// CredentialStatus 只报告是否填写，令牌有效性未经平台验证。
func (*Parser) CredentialStatus(raw string) string {
	if raw == "" {
		return "未填写"
	}
	return "已填写，登录状态未验证"
}

// LoginHint 说明游客解析和客户端登录的可用范围。
func (*Parser) LoginHint() string {
	return "B 站目前使用游客解析，暂不支持扫码登录和令牌刷新。"
}
