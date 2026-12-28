// Package config 绑定插件配置，校验平台模板并写回凭证变更。
package config

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/AlonaBot/AlonaBot/sdk"
	sdkconfig "github.com/AlonaBot/AlonaBot/sdk/config"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

const (
	credentialKey = "credential"
	bytesPerMiB   = 1 << 20
)

// Config 保存一次绑定的有效配置，包含当前会话的发送方式。
type Config struct {
	AutoParse          bool
	Delivery           string
	Quality            string
	CompressOversize   bool
	MaxInputMiB        int64 `config:"max_input_mib"`
	MaxSizeMiB         int64 `config:"max_size_mib"`
	MaxDurationSeconds int64
	TimeoutSeconds     int
	DedupSeconds       int
	MaxConcurrent      int
	Networks           []sdkconfig.Template
	Parsers            []sdkconfig.Template
}

// Register 在启动和热更新时检查基础配置，拒绝无效网络策略和客户端凭证。
func Register(p *sdk.Plugin, factory *parser.Factory) {
	registerRoutes(p)
	check := func(view sdkconfig.Config) error {
		var cfg Config
		if err := view.Bind(&cfg); err != nil {
			return err
		}
		routes, err := cfg.routes()
		if err != nil {
			return err
		}
		seen := make(map[string]bool)
		for _, entry := range cfg.Parsers {
			platform, err := factory.GetByName(entry.Key())
			if err != nil {
				return err
			}
			var fields struct{ Route string }
			if err := entry.Bind(&fields); err != nil {
				return err
			}
			if _, err := routes.lookup(fields.Route); err != nil {
				return fmt.Errorf("%s: %w", entry.Key(), err)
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

// Options 固定首条匹配的服务和网络设置，客户端凭证留在配置层。
func (v Config) Options(platform string) (video.Options, error) {
	var service struct{ Endpoint, Token, Route string }
	for _, row := range v.Parsers {
		if row.Key() == platform {
			if err := row.Bind(&service); err != nil {
				return video.Options{}, err
			}
			break
		}
	}
	routes, err := v.routes()
	if err != nil {
		return video.Options{}, err
	}
	selected, err := routes.lookup(service.Route)
	if err != nil {
		return video.Options{}, err
	}
	limits := video.Limits{Bytes: v.MaxSizeMiB * bytesPerMiB, Duration: time.Duration(v.MaxDurationSeconds) * time.Second}
	if v.Quality != "" && v.Quality != "auto" {
		limits.Quality, err = strconv.Atoi(v.Quality)
		if err != nil {
			return video.Options{}, fmt.Errorf("invalid quality preference")
		}
	}
	if v.CompressOversize && v.MaxInputMiB > v.MaxSizeMiB && v.MaxInputMiB <= 200 {
		limits.InputBytes = v.MaxInputMiB * bytesPerMiB
	}
	return video.Options{
		Limits:   limits,
		Network:  selected,
		Endpoint: service.Endpoint, Token: service.Token,
	}, nil
}
