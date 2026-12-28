// Package config 绑定插件配置，校验平台模板并写回凭证变更。
package config

import (
	"context"
	"fmt"
	"slices"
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
	AutoParse                bool
	DisabledPlatforms        []string
	PreferredSizeMiB         int64 `config:"preferred_size_mib"`
	PreferredDurationSeconds int64
	MaxLinks                 int
	Delivery                 string
	Quality                  string
	CompressOversize         bool
	MaxInputMiB              int64 `config:"max_input_mib"`
	MaxSizeMiB               int64 `config:"max_size_mib"`
	MaxDurationSeconds       int64
	TimeoutSeconds           int
	DedupSeconds             int
	MaxConcurrent            int
	Networks                 []sdkconfig.Template
	Parsers                  []sdkconfig.Template
	ShowSummary              bool
	ResolverFallback         bool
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

// Allowed 只检查当前配置的禁用列表，整体开关由会话层决定。
func (v Config) Allowed(platform string) bool { return !slices.Contains(v.DisabledPlatforms, platform) }

// Options 固定首条匹配的服务和网络设置，客户端凭证留在配置层。
func (v Config) Options(platform string) (video.Options, error) {
	var service struct{ Endpoint, Token, Route string }
	var backups []video.Resolver
	first := true
	for _, row := range v.Parsers {
		if row.Key() != platform {
			continue
		}
		var fields struct{ Endpoint, Token, Route string }
		if err := row.Bind(&fields); err != nil {
			return video.Options{}, err
		}
		if first {
			service = fields
			first = false
			if !v.ResolverFallback {
				break
			}
			continue
		}
		if fields.Endpoint == "" {
			continue
		}
		if service.Endpoint == "" {
			service.Endpoint, service.Token = fields.Endpoint, fields.Token
			continue
		}
		backups = append(backups, video.Resolver{Endpoint: fields.Endpoint, Token: fields.Token})
		if len(backups) == video.MaxResolvers-1 {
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
	size, duration := v.MaxSizeMiB, v.MaxDurationSeconds
	if v.PreferredSizeMiB > 0 {
		size = min(size, v.PreferredSizeMiB)
	}
	if v.PreferredDurationSeconds > 0 {
		duration = min(duration, v.PreferredDurationSeconds)
	}
	limits := video.Limits{Bytes: size * bytesPerMiB, Duration: time.Duration(duration) * time.Second}
	if v.Quality != "" && v.Quality != "auto" {
		limits.Quality, err = strconv.Atoi(v.Quality)
		if err != nil {
			return video.Options{}, fmt.Errorf("invalid quality preference")
		}
	}
	if v.CompressOversize && v.MaxInputMiB > size && v.MaxInputMiB <= 200 {
		limits.InputBytes = v.MaxInputMiB * bytesPerMiB
	}
	return video.Options{
		Limits:   limits,
		Network:  selected,
		Endpoint: service.Endpoint, Token: service.Token, Backups: backups, ShowSummary: v.ShowSummary,
	}, nil
}
