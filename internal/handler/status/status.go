// Package status 向管理员展示本地解析能力和本次运行的最近解析记录。
package status

import (
	"fmt"
	"os/exec"
	"strings"

	"github.com/AlonaBot/AlonaBot/sdk"
	"github.com/AlonaBot/AlonaBot/sdk/permission"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/task"
)

// Register 只允许管理员查看汇总状态。查询不执行媒体工具、不解析链接、不请求站点。
func Register(plugin *sdk.Plugin, factory *parser.Factory, runner *task.Runner) {
	plugin.Command("解析状态").Permission(permission.Admin).Description("查看本地依赖、任务负载和最近解析结果").Handle(func(c *sdk.CommandContext) error {
		var limits struct{ MaxConcurrent int }
		if err := c.Config().Bind(&limits); err != nil {
			return err
		}
		return c.Reply(summary(factory, runner, limits.MaxConcurrent))
	})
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
		fmt.Fprintf(&out, "\n%s：", name)
		if !platform.CanResolve() {
			out.WriteString("仅识别")
			continue
		}
		out.WriteString("已实现，")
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
