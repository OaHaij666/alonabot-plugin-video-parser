package parser_test

import (
	"context"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AlonaBot/AlonaBot/plugintest"

	plugin "github.com/OaHaij666/alonabot-plugin-video-parser"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/config"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/diagnostic"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

// 只登记公开样例。QQ 空间等含分享参数的地址仅在本次进程中提供。
var publicSamples = map[string]string{
	"bilibili":  "https://www.bilibili.com/video/BV13RSjz5EmB",
	"acfun":     "https://www.acfun.cn/v/ac35457073",
	"douyin":    "https://v.douyin.com/-_FktT-7sCk/",
	"kuaishou":  "https://v.kuaishou.com/JT195ZHT",
	"weibo":     "https://m.weibo.cn/detail/4189191225395228",
	"xhs":       "https://www.xiaohongshu.com/explore/69ce30d3000000002100791c",
	"zhihu":     "https://www.zhihu.com/zvideo/1342930761977176064",
	"tiktok":    "https://www.tiktok.com/@barudakhb_/video/6984138651336838402",
	"youtube":   "https://www.youtube.com/watch?v=jNQXAC9IVRw",
	"instagram": "https://www.instagram.com/reel/Chunk8-jurw/",
	"twitter":   "https://x.com/i/status/719944021058060289",
}

func platforms(t *testing.T, f *parser.Factory, filter string) []parser.Parser {
	t.Helper()
	if filter == "" {
		return f.Parsers()
	}
	var selected []parser.Parser
	seen := map[string]bool{}
	for _, name := range strings.Split(filter, ",") {
		p, err := f.GetByName(name)
		if err != nil || seen[p.Name()] {
			t.Fatal("unknown or duplicate platform")
		}
		seen[p.Name()] = true
		selected = append(selected, p)
	}
	return selected
}

func budget(t *testing.T, key string, fallback, max int) int {
	t.Helper()
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > max {
		t.Fatalf("%s must be between 1 and %d", key, max)
	}
	return n
}

// publicConfig 通过临时 Core 绑定真实网络模板，不读取运营配置或保存凭证。
func publicConfig(t *testing.T, f *parser.Factory, single string) config.Config {
	dns := os.Getenv("VIDEO_TEST_DNS")
	if dns == "" {
		dns = "system"
	}
	if dns != "system" && dns != "google" && dns != "cloudflare" {
		t.Fatal("invalid VIDEO_TEST_DNS")
	}
	scope := os.Getenv("VIDEO_TEST_NETWORK_PLATFORMS")
	if scope == "" {
		scope = "instagram,twitter,youtube,tiktok"
		if single != "" {
			scope = single
		}
	}
	rows := []map[string]any{}
	for _, p := range platforms(t, f, scope) {
		if p.CanResolve() {
			rows = append(rows, map[string]any{p.Name(): map[string]string{"route": "sample"}})
		}
	}
	raw, err := json.Marshal(map[string]any{
		"networks": []any{map[string]any{"route": map[string]string{"name": "sample", "dns": dns, "proxy": os.Getenv("VIDEO_TEST_PROXY")}}},
		"parsers":  rows,
	})
	if err != nil {
		t.Fatal("cannot encode test network")
	}
	p := plugin.New()
	plugintest.New(t).Plugin(p).Config(p, string(raw)).Start()
	var cfg config.Config
	if err := p.Config().Bind(&cfg); err != nil {
		t.Fatal("cannot bind test network")
	}
	// 测试预算允许超过 WebUI 的单文件上限，不改变插件配置。
	cfg.MaxSizeMiB = int64(budget(t, "VIDEO_TEST_MAX_MIB", int(cfg.MaxSizeMiB), 200))
	cfg.TimeoutSeconds = budget(t, "VIDEO_TEST_TIMEOUT_SECONDS", cfg.TimeoutSeconds, 600)
	return cfg
}

func TestDownloadPublicVideo(t *testing.T) {
	if os.Getenv("VIDEO_TEST_PUBLIC") != "1" {
		t.Skip("set VIDEO_TEST_PUBLIC=1 to enable public downloads")
	}
	f := parser.NewFactory()
	raw, filter := os.Getenv("VIDEO_TEST_PUBLIC_URL"), os.Getenv("VIDEO_TEST_PLATFORMS")
	single := ""
	if raw != "" {
		p, _, err := f.GetByURL(raw)
		if err != nil || filter != "" {
			t.Fatal("expected one supported URL without VIDEO_TEST_PLATFORMS")
		}
		single, filter = p.Name(), p.Name()
	}
	selected := platforms(t, f, filter)
	cfg := publicConfig(t, f, single)
	var results []sampleResult
	for _, p := range selected {
		name := p.Name()
		url := publicSamples[name]
		if name == "qzone" {
			url = os.Getenv("VIDEO_TEST_QZONE_URL")
		}
		if single != "" {
			url = raw
		}
		// 每条样例返回后即清理下载目录；失败不会阻止其他样例和报告生成。
		t.Run(name, func(t *testing.T) {
			r := downloadSample(t, f, p, cfg, url)
			results = append(results, r)
			if r.Status == "failed" {
				t.Errorf("%s: %s", r.Stage, r.Reason)
			}
		})
	}
	writeReports(t, results)
}

func downloadSample(t *testing.T, f *parser.Factory, p parser.Parser, cfg config.Config, raw string) sampleResult {
	opts, err := cfg.Options(p.Name())
	if err != nil {
		t.Fatal("invalid network template")
	}
	r := sampleResult{
		Platform: p.Name(), Network: "direct", DNS: opts.Network.DNS,
		MaxMiB: cfg.MaxSizeMiB, Timeout: cfg.TimeoutSeconds, MaxSeconds: cfg.MaxDurationSeconds,
	}
	if opts.Network.Proxy != "" {
		r.Network = "proxy"
	}
	switch {
	case !p.CanResolve():
		r.Status = "recognition_only"
		return r
	case raw == "":
		r.Status = "missing"
		return r
	}
	r.Status = "failed"
	_, item, err := f.GetByURL(raw)
	if err != nil || item.Platform != p.Name() {
		r.Stage, r.Reason = "match", "invalid_fixture"
		return r
	}
	var mu sync.Mutex
	var failures []string
	ctx, cancel := context.WithTimeout(t.Context(), time.Duration(cfg.TimeoutSeconds)*time.Second)
	defer cancel()
	ctx = diagnostic.WithObserver(diagnostic.Start(ctx, p.Name()), func(strategy, stage, reason string) {
		if reason == "ok" {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		failures = append(failures, strategy+"/"+stage+":"+reason)
	})
	start := time.Now()
	file, err := p.Parse(ctx, item, t.TempDir(), opts)
	r.Elapsed = time.Since(start).Milliseconds()
	mu.Lock()
	r.Failures = append([]string(nil), failures...)
	mu.Unlock()
	if err != nil {
		r.Stage, r.Reason = "parse", video.Reason(err)
		for i := len(r.Failures) - 1; i >= 0; i-- {
			stage, reason, _ := strings.Cut(r.Failures[i], ":")
			if reason == r.Reason {
				r.Stage = stage
				break
			}
		}
		return r
	}
	if !r.probe(t.Context(), file.Path) {
		r.Stage, r.Reason = "ffprobe", "probe_failed"
		return r
	}
	r.Status = "success"
	return r
}
