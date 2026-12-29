package plugin_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/AlonaBot/AlonaBot/plugintest"
	"github.com/AlonaBot/AlonaBot/sdk"
	"github.com/AlonaBot/AlonaBot/sdk/message"

	plugin "github.com/OaHaij666/alonabot-plugin-video-parser"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/config"
)

// profileRequest 只操作 plugintest 创建的临时 Core，不读取宿主配置或连接外部管理服务。
func profileRequest(t *testing.T, h *plugintest.Harness, method, path string, body any) string {
	t.Helper()
	c := h.DebugClient()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, c.URL+"/api/v1/profiles"+path, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	req.Host = c.Host
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%s profiles%s: %s", method, path, resp.Status)
	}
	var result struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	return result.ID
}

func TestSharedSessionProfiles(t *testing.T) {
	fixture := offlineConfig(t, map[string]any{"max_size_mib": 32, "max_duration_seconds": 90})
	const bili = "https://www.bilibili.com/video/av1"
	const douyin = "https://www.douyin.com/video/1234567890"
	p := plugin.New()
	// 探针读取和自动解析监听器相同的调用快照，验证 Profile 偏好只会收紧全局限制。
	p.OnMessage().ID("test.profile").Handle(func(c *sdk.MessageContext, payload *message.CreatedPayload) error {
		if payload.Chain.Text() != "probe" {
			return nil
		}
		var cfg config.Config
		if err := c.Config().Bind(&cfg); err != nil {
			return err
		}
		opts, err := cfg.Options("bilibili")
		if err != nil {
			return err
		}
		return c.Reply(fmt.Sprintf("%s %d %d", cfg.Delivery, opts.Limits.Bytes>>20, opts.Limits.Duration/time.Second))
	})
	user := plugintest.User{ID: "owner"}
	h := plugintest.New(t).Plugin(p).Config(p, fixture).Admin(user.ID).Start()
	update := func(id string, overrides map[string]any) {
		t.Helper()
		profileRequest(t, h, http.MethodPatch, "/"+id+"/plugins/alonabot-plugin-video-parser", map[string]any{"overrides": overrides})
	}
	create := func(name string, overrides map[string]any) string {
		t.Helper()
		id := profileRequest(t, h, http.MethodPost, "", map[string]string{"name": name, "color": "teal"})
		update(id, overrides)
		return id
	}
	bind := func(room string, id any) {
		t.Helper()
		profileRequest(t, h, http.MethodPut, "/assignments/sessions", map[string]any{"session": plugintest.InstanceID + ":group:" + room, "profile": id})
	}
	a := create("bili", map[string]any{"disabled_platforms": []string{"douyin"}, "delivery": "file", "preferred_size_mib": 8, "preferred_duration_seconds": 30})
	b := create("douyin", map[string]any{"disabled_platforms": []string{"bilibili"}, "preferred_size_mib": 80, "preferred_duration_seconds": 300})
	bind("a", a)
	bind("b", b)
	bind("shared", a)
	send := func(room, text string) plugintest.Result { return h.Text(plugintest.Group(room), user, text) }
	send("a", "probe").RequireReply(t, "file 8 30")
	send("b", "probe").RequireReply(t, "video 32 90")
	send("base", "probe").RequireReply(t, "video 32 90")
	requireQuiet(t, send("a", douyin))
	requireQuiet(t, send("b", bili))
	send("a", douyin+" "+bili).RequireReply(t, offlineFailure)
	send("b", bili+" "+douyin).RequireReply(t, offlineFailure)
	send("base", bili).RequireReply(t, offlineFailure)
	send("base", douyin).RequireReply(t, offlineFailure)

	// 同一 Profile 的不同会话独立保存命令开关，换绑一个群不应影响另一个群。
	send("a", "/关闭解析").RequireReply(t, "已在当前会话关闭自动解析。")
	requireQuiet(t, send("a", bili))
	send("shared", bili).RequireReply(t, offlineFailure)
	bind("shared", b)
	requireQuiet(t, send("shared", bili))
	send("shared", douyin).RequireReply(t, offlineFailure)
	send("shared", "probe").RequireReply(t, "video 32 90")
	send("a", "probe").RequireReply(t, "file 8 30")
	update(b, map[string]any{"auto_parse": false})
	requireQuiet(t, send("b", douyin))
	requireQuiet(t, send("shared", douyin))
	send("b", "/启用解析").RequireReply(t, "已在当前会话启用自动解析。")
	send("b", douyin).RequireReply(t, offlineFailure)
	requireQuiet(t, send("b", bili))
	requireQuiet(t, send("shared", douyin))

	// 解绑立即恢复基础配置；清空列表和偏好不能更改其他会话的命令开关。
	bind("shared", nil)
	send("shared", bili).RequireReply(t, offlineFailure)
	send("shared", douyin).RequireReply(t, offlineFailure)
	update(b, map[string]any{"disabled_platforms": []string{}})
	send("b", bili).RequireReply(t, offlineFailure)
	// 恢复继承不会重置其他会话，后续 Profile 更新也不需要再次执行命令。
	checkStatus := func(room string, want ...string) {
		t.Helper()
		r := send(room, "/解析状态")
		for _, part := range want {
			if len(r.Sends) != 1 || !strings.Contains(r.Sends[0].Text(), part) {
				t.Fatalf("%s 的解析状态缺少 %s", room, part)
			}
		}
	}
	checkStatus("a", "关闭（会话命令覆盖", "禁用平台：douyin", "发送方式：MP4 文件", "发送上限：8 MiB，30 秒")
	send("b", "/恢复默认解析").RequireReply(t, "当前会话的解析开关已恢复跟随 Profile 或基础配置。")
	checkStatus("b", "关闭（跟随 Profile 或基础配置）", "发送上限：32 MiB，90 秒")
	requireQuiet(t, send("b", bili))
	update(b, map[string]any{"auto_parse": true, "quality": "720"})
	checkStatus("b", "开启（跟随 Profile 或基础配置）", "清晰度偏好：720p")
	send("b", bili).RequireReply(t, offlineFailure)
	update(a, map[string]any{"preferred_size_mib": 0, "preferred_duration_seconds": 0})
	send("a", "probe").RequireReply(t, "file 32 90")
	requireQuiet(t, send("a", bili))
}
