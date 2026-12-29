// Package status 向管理员展示本地解析能力和本次运行的最近解析记录。
package status

import (
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/AlonaBot/AlonaBot/sdk"
	"github.com/AlonaBot/AlonaBot/sdk/permission"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/config"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/exception"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/session"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/task"
)

// Register 只允许管理员查看汇总状态。查询不执行媒体工具、不解析链接、不请求站点。
func Register(plugin *sdk.Plugin, factory *parser.Factory, runner *task.Runner) {
	plugin.Command("解析状态").Permission(permission.Admin).Description("查看当前会话配置、本地依赖、任务负载和最近解析结果").Handle(func(c *sdk.CommandContext) error {
		if !session.Allowed(c.Event()) {
			return c.Reply(exception.ChatRequired)
		}
		var cfg config.Config
		if err := c.Config().Bind(&cfg); err != nil {
			return err
		}
		enabled, overridden, err := session.Resolve(c, c.Session(), cfg.AutoParse)
		if err != nil {
			return err
		}
		settings, err := sessionSettings(cfg, enabled, overridden)
		if err != nil {
			return err
		}
		return c.Reply(settings + "\n\n" + summary(factory, runner, cfg.MaxConcurrent))
	})
}

// sessionSettings 仅展示非敏感的生效值，沿用任务计算的大小、时长和清晰度。
func sessionSettings(cfg config.Config, enabled, overridden bool) (string, error) {
	limits, err := cfg.Limits()
	if err != nil {
		return "", err
	}
	state, source := "关闭", "跟随 Profile 或基础配置"
	if enabled {
		state = "开启"
	}
	if overridden {
		source = "会话命令覆盖，可用 /恢复默认解析 取消"
	}
	disabled := strings.Join(cfg.DisabledPlatforms, "、")
	if disabled == "" {
		disabled = "无"
	}
	delivery := "视频消息"
	switch cfg.Delivery {
	case "file":
		delivery = "MP4 文件"
	case "video_fallback":
		delivery = "视频消息，明确拒收或不支持时尝试附件"
	}
	quality := "自动"
	if limits.Quality > 0 {
		quality = fmt.Sprintf("%dp", limits.Quality)
	}
	return fmt.Sprintf("当前会话\n自动解析和引用解析：%s（%s）\n禁用平台：%s\n发送方式：%s\n清晰度偏好：%s\n发送上限：%d MiB，%d 秒",
		state, source, disabled, delivery, quality, limits.Bytes>>20, limits.Duration/time.Second), nil
}

// summary 仅显示固定工具名称和平台标识，不拼接系统路径或未经处理的错误。
func summary(factory *parser.Factory, runner *task.Runner, limit int) string {
	running, latest := runner.Snapshot()
	var out strings.Builder
	fmt.Fprintf(&out, "视频解析状态\n运行中：%d/%d 批\n依赖：", running, limit)
	for i, name := range []string{"yt-dlp", "ffmpeg", "ffprobe"} {
		if i > 0 {
			out.WriteString("、")
		}
		state := "已找到"
		if _, err := exec.LookPath(name); err != nil {
			state = "缺失"
		}
		fmt.Fprintf(&out, "%s %s", name, state)
	}
	out.WriteString("\n本次运行最近解析（不含投递，非实时探测）：")
	for _, platform := range factory.Parsers() {
		name := platform.Name()
		fmt.Fprintf(&out, "\n%s：已实现，", name)
		result, ok := latest[name]
		if !ok {
			out.WriteString("未测试")
			continue
		}
		state := "失败"
		if result.Success {
			state = "成功"
		}
		fmt.Fprintf(&out, "%s %s", state, result.At.Format("01-02 15:04:05 MST"))
	}
	return out.String()
}
