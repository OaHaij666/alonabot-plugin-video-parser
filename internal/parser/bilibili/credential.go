package bilibili

import (
	"context"
	"errors"
	"net/http"
	"strings"
)

const (
	sessionCookie     = "SESSDATA"
	sessionStatusPath = "/x/web-interface/nav"
	notLoggedIn       = -101
)

// CheckSession 查询平台当前是否接受已配置的会话。明确未登录时返回 false、nil；
// 网络错误和无法判断的响应不等于失效。调用方负责权限与超时。
func CheckSession(ctx context.Context, client *http.Client, raw string) (bool, error) {
	session, err := sessionValue(raw)
	if err != nil || session == "" {
		return false, err
	}
	var status struct{ IsLogin *bool }
	err = get(ctx, fixedOriginClient(client), sessionStatusPath, nil, session, &status)
	var apiErr apiCodeError
	if errors.As(err, &apiErr) && apiErr.code == notLoggedIn {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if status.IsLogin == nil {
		return false, errors.New("bilibili: missing login status")
	}
	return *status.IsLogin, nil
}

// DisplayName 返回命令中显示的平台名。
func (*Parser) DisplayName() string { return "B 站" }

// ValidateCredential 只检查单个 SESSDATA 的格式；留空表示游客。
func (*Parser) ValidateCredential(raw string) error {
	_, err := sessionValue(raw)
	return err
}

// sessionValue 接受裸值或 SESSDATA= 前缀，不接受整段 Cookie、JSON 或未转义的分隔符。
func sessionValue(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	value := strings.TrimPrefix(raw, sessionCookie+"=")
	if len(value) == 0 || len(value) > 4096 || strings.ContainsAny(value, " \t,;\"\\{}") || (&http.Cookie{Name: sessionCookie, Value: value}).Valid() != nil {
		return "", errors.New("B 站凭证只接受 SESSDATA 的值，不接受完整 Cookie 或令牌 JSON")
	}
	return value, nil
}

// CredentialStatus 只报告本地配置状态，不把凭证格式有效视为平台已登录。
func (p *Parser) CredentialStatus(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return "游客模式"
	}
	if p.ValidateCredential(raw) != nil {
		return "凭证格式异常，使用游客模式"
	}
	return "已保存 SESSDATA，未实时验证"
}

// LoginHint 说明管理员私聊下可用的登录方式。
func (*Parser) LoginHint() string {
	return "私聊发送 /解析器登录 B站 扫码，或在管理端填写 B 站 SESSDATA。可用 /解析器登录 B站 验证 查询当前登录状态。"
}
