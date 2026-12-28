// Package plugin 注册视频链接自动解析和管理员命令。
package plugin

import (
	"github.com/AlonaBot/AlonaBot/sdk"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/config"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/handler"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/listener"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/task"
)

// New 创建独立的插件实例。命令和消息监听器共享解析器与本实例的任务状态。
func New() *sdk.Plugin {
	p := sdk.NewPlugin()
	factory := parser.NewFactory()
	config.Register(p, factory)
	runner := new(task.Runner)
	handler.Register(p, factory, runner)
	listener.Register(p, factory, runner)
	return p
}
