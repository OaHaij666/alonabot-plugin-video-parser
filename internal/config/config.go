// Package config 绑定插件配置，校验平台模板并按修订号写回凭证变更。
package config

import (
	"context"
	"fmt"
	"time"

	"github.com/AlonaBot/AlonaBot/sdk"
	sdkconfig "github.com/AlonaBot/AlonaBot/sdk/config"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

const (
	parsersKey    = "parsers"
	endpointKey   = "endpoint"
	credentialKey = "credential"
	bytesPerMiB   = 1 << 20
	fileDelivery  = "file"
)

// Values 保存一次绑定的有效配置，包含当前会话的发送方式。
type Values struct {
	AutoParse          bool
	Delivery           string
	MaxSizeMiB         int64 `config:"max_size_mib"`
	MaxDurationSeconds int64
	TimeoutSeconds     int
	DedupSeconds       int
	MaxConcurrent      int
	Proxy              string
	DNSOverHTTPS       string
	Parsers            []sdkconfig.Template
}

// Register 在启动和热更新时检查基础配置，拒绝重复或无效的客户端凭证。
func Register(p *sdk.Plugin, factory *parser.Factory) {
	check := func(view sdkconfig.Config) error {
		var cfg Values
		if err := view.Bind(&cfg); err != nil {
			return err
		}
		seen := make(map[string]bool)
		for _, entry := range cfg.Parsers {
			platform, err := factory.GetByName(entry.Key())
			if err != nil {
				return err
			}
			account, ok := platform.(parser.CredentialParser)
			if !ok {
				continue
			}
			raw, err := bindCredential(entry)
			if err != nil {
				return err
			}
			if seen[entry.Key()] && raw != "" {
				return fmt.Errorf("请只在第一条 %s 配置中填写客户端凭证", account.DisplayName())
			}
			seen[entry.Key()] = true
			if err := account.ValidateCredential(raw); err != nil {
				return err
			}
		}
		return nil
	}
	p.OnStart(func(context.Context) error { return check(p.Config()) })
	p.OnConfigChanged(func(_ context.Context, change sdkconfig.Change) error { return check(change.New) })
}

// AsFile 指示当前会话是否要求以附件发送视频。
func (v Values) AsFile() bool { return v.Delivery == fileDelivery }

// Options 仅提取首条匹配的服务配置，客户端凭证留在配置层。
func (v Values) Options(platform string) (video.Options, error) {
	var service struct{ Endpoint, Token string }
	for _, row := range v.Parsers {
		if row.Key() == platform {
			if err := row.Bind(&service); err != nil {
				return video.Options{}, err
			}
			break
		}
	}
	return video.Options{
		Limits: video.Limits{Bytes: v.MaxSizeMiB * bytesPerMiB, Duration: time.Duration(v.MaxDurationSeconds) * time.Second},
		Proxy:  v.Proxy, DNSOverHTTPS: v.DNSOverHTTPS,
		Endpoint: service.Endpoint, Token: service.Token,
	}, nil
}
