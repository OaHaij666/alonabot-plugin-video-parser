package bilibili

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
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

// CredentialStatus 仅使用明确的本地 Unix 秒级过期时间，不根据相对有效期推断登录成功。
func (p *Parser) CredentialStatus(raw string) string {
	if raw == "" {
		return "未填写"
	}
	var token struct {
		ExpiresAt int64 `json:"expires_at"`
	}
	if err := p.ValidateCredential(raw); err != nil || json.Unmarshal([]byte(raw), &token) != nil || token.ExpiresAt < 0 {
		return "不可用，凭证格式异常"
	}
	if token.ExpiresAt > 0 && token.ExpiresAt <= time.Now().Unix() {
		return "已过期（本地时间），仍使用游客解析"
	}
	return "已填写，登录状态未验证"
}

// LoginHint 说明游客解析和客户端登录的可用范围。
func (*Parser) LoginHint() string {
	return "B 站目前使用游客解析，暂不支持扫码登录和令牌刷新。"
}
