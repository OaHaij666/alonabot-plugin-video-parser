// Package handler 统一注册视频解析插件的用户和管理员命令。
package handler

import (
	"github.com/AlonaBot/AlonaBot/sdk"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/handler/disable"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/handler/enable"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/handler/login"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/handler/logout"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/handler/quote"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/handler/reset"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/handler/status"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/task"
)

// Register 为当前插件注册引用解析、会话开关、凭证管理和本地状态查询命令。
func Register(plugin *sdk.Plugin, factory *parser.Factory, runner *task.Runner) {
	quote.Register(plugin, factory, runner)
	status.Register(plugin, factory, runner)
	enable.Register(plugin)
	disable.Register(plugin)
	reset.Register(plugin)
	loginFlow := login.Register(plugin, factory)
	logout.Register(plugin, factory, loginFlow.Clear)
}
