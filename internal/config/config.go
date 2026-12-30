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

const bytesPerMiB = 1 << 20

// Config 保存一次绑定的有效配置，包含当前会话的发送方式。
type Config struct {
	AutoParse                bool
	DisableCoordination      bool // 旧版 OneBot 不支持表情认领时改用独立解析。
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
	Parsers                  []sdkconfig.Template // 兼容旧版按平台配置的服务。
	Resolvers                []sdkconfig.Template
	HeyboxDisableBrowser     bool
	HeyboxBrowserPath        string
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
		if err := factory.GetCredentialParser("bilibili").ValidateCredential(BilibiliSession(view)); err != nil {
			return err
		}
		_, err := cfg.platformOptions()
		return err
	}
	p.OnStart(func(context.Context) error { return check(p.Config()) })
	p.OnConfigChanged(func(_ context.Context, change sdkconfig.Change) error { return check(change.New) })
}

// Allowed 只检查当前配置的禁用列表，整体开关由会话层决定。
func (v Config) Allowed(platform string) bool { return !slices.Contains(v.DisabledPlatforms, platform) }

// Options 固定一个平台的网络、服务和媒体策略，不携带客户端登录态。
func (v Config) Options(platform string) (video.Options, error) {
	all, err := v.platformOptions()
	if err != nil {
		return video.Options{}, err
	}
	opts := all[platform]
	if opts.Network.DNS == "" {
		opts.Network.DNS = "system"
	}
	opts.ShowSummary = v.ShowSummary
	opts.Limits, err = v.Limits()
	return opts, err
}

// Limits 将会话偏好收紧到全局上限，供任务和管理命令共用。
func (v Config) Limits() (video.Limits, error) {
	size, duration := v.MaxSizeMiB, v.MaxDurationSeconds
	if v.PreferredSizeMiB > 0 {
		size = min(size, v.PreferredSizeMiB)
	}
	if v.PreferredDurationSeconds > 0 {
		duration = min(duration, v.PreferredDurationSeconds)
	}
	limits := video.Limits{Bytes: size * bytesPerMiB, Duration: time.Duration(duration) * time.Second}
	if v.Quality != "" && v.Quality != "auto" {
		quality, err := strconv.Atoi(v.Quality)
		if err != nil {
			return video.Limits{}, fmt.Errorf("invalid quality preference")
		}
		limits.Quality = quality
	}
	if v.CompressOversize && v.MaxInputMiB > size && v.MaxInputMiB <= 200 {
		limits.InputBytes = v.MaxInputMiB * bytesPerMiB
	}
	return limits, nil
}
