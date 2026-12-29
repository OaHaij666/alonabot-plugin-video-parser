package heybox

import (
	"bytes"
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/network"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/ytdlp"
)

const (
	renderTimeout = 20 * time.Second
	maxDOMBytes   = 4 << 20
)

// render 用独立的临时配置渲染规范化帖子页。只返回 DOM，不处理登录或验证码。
func render(ctx context.Context, page, path, dir string, options network.Options) ([]byte, error) {
	// 1. 只接受小黑盒的 HTTPS 帖子，避免将任意输入传给浏览器。
	u, err := url.Parse(page)
	if err != nil || network.CheckURL(u) != nil || u.Scheme != "https" || u.Host != "www.xiaoheihe.cn" || !strings.HasPrefix(u.Path, "/app/bbs/link/") {
		return nil, network.ErrInvalidURL
	}
	binary, err := findBrowser(path)
	if err != nil {
		return nil, err
	}
	root, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	profile, err := os.MkdirTemp(root, "heybox-browser-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(profile)

	// 2. 取消浏览器隐式的回环直连例外，让本地目标也接受代理的公网检查。
	ctx, cancel := context.WithTimeout(ctx, renderTimeout)
	defer cancel()
	proxy, err := ytdlp.StartProxy(ctx, options)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", video.ErrBackend, err)
	}
	out := &domOutput{stop: cancel}
	err = video.RunHelper(ctx, profile, binary, out,
		"--headless", "--dump-dom", "--virtual-time-budget=5000",
		"--no-first-run", "--no-default-browser-check", "--disable-background-networking", "--disable-extensions",
		"--disable-quic", "--force-webrtc-ip-handling-policy=disable_non_proxied_udp",
		"--proxy-server="+proxy, "--proxy-bypass-list=<-loopback>", "--user-data-dir="+profile, page)
	if out.overflow {
		return nil, video.ErrFormat
	}
	if err != nil {
		return nil, err
	}
	if out.buf.Len() == 0 {
		return nil, video.ErrUnavailable
	}
	return out.buf.Bytes(), nil
}

// findBrowser 仅在未指定路径时自动发现浏览器，显式配置错误不回退。
func findBrowser(path string) (string, error) {
	if path != "" {
		if filepath.IsAbs(path) {
			if binary, err := exec.LookPath(path); err == nil {
				return binary, nil
			}
		}
		return "", video.ErrHelper
	}
	names := []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "microsoft-edge", "microsoft-edge-stable"}
	switch runtime.GOOS {
	case "darwin":
		for _, name := range []string{"Google Chrome", "Chromium", "Microsoft Edge"} {
			names = append(names, filepath.Join("/Applications", name+".app", "Contents/MacOS", name))
		}
	case "windows":
		names = append(names, "chrome.exe", "msedge.exe")
		for _, key := range []string{"ProgramFiles", "ProgramFiles(x86)", "LOCALAPPDATA"} {
			if root := os.Getenv(key); filepath.IsAbs(root) {
				names = append(names, filepath.Join(root, "Google/Chrome/Application/chrome.exe"),
					filepath.Join(root, "Microsoft/Edge/Application/msedge.exe"), filepath.Join(root, "Chromium/Application/chrome.exe"))
			}
		}
	}
	for _, name := range names {
		if binary, err := exec.LookPath(name); err == nil && filepath.IsAbs(binary) {
			return binary, nil
		}
	}
	return "", video.ErrHelper
}

type domOutput struct {
	buf      bytes.Buffer
	stop     context.CancelFunc
	overflow bool
}

// Write 在 DOM 超限时终止浏览器，避免解析截断的页面。
func (o *domOutput) Write(p []byte) (int, error) {
	if len(p) > maxDOMBytes-o.buf.Len() {
		o.overflow = true
		o.stop()
		return 0, video.ErrFormat
	}
	return o.buf.Write(p)
}
