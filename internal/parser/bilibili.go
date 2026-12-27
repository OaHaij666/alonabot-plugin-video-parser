package parser

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser/bilibili"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

func (a *access) bilibili() (video.File, error) {
	if file, err, done := a.external(); done {
		return file, err
	}
	page, err := a.extractorURL(a.ctx, a.item)
	if err != nil {
		return video.File{Info: a.info}, err
	}
	file, err := a.extractPage(extractor{names: "BiliBili", fallback: bilibili.Download}, page.String())
	// Generic page metadata may describe the first part regardless of the requested CID.
	if terminal(err) || page.Query().Get("p") != "1" {
		return file, err
	}
	a.info, a.extractorErr = file.Info, err
	return a.page(nil)
}

type bilibiliParser struct{ platformParser }

func (*bilibiliParser) DisplayName() string { return "B 站" }

func (*bilibiliParser) ValidateCredential(raw string) error {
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

func (*bilibiliParser) CredentialStatus(raw string) string {
	if raw == "" {
		return "未填写"
	}
	return "已填写，登录状态未验证"
}

func (*bilibiliParser) LoginHint() string {
	return "B 站目前使用游客解析，暂不支持扫码登录和令牌刷新。"
}
