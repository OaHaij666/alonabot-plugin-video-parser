// Package video 下载并校验待上传的视频。
//
// [Download] 从候选格式中选择媒体，[DownloadMP4] 下载单个直链。
// 两者通过 [Verify] 校验本地文件，调用方负责清理输出目录。
package video

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/bytelimit"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/diagnostic"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/network"
)

const (
	// MIME 用于上传和发送已校验的 MP4。
	MIME = "video/mp4"
	// Filename 为聊天附件的默认文件名。
	Filename = "video.mp4"
)

var (
	// ErrPlatformPending 表示已识别平台，但尚无下载策略。
	ErrPlatformPending = errors.New("video parsing is not implemented for this platform")
	// ErrUnavailable 表示来源未提供可用的视频。
	ErrUnavailable = errors.New("source did not provide a playable video")
	// ErrRegionUnavailable 表示站点明确返回了当地服务停止的说明页。
	ErrRegionUnavailable = errors.New("source returned regional service discontinuation notice")
	// ErrDuration 表示播放时长超过配置上限。
	ErrDuration = errors.New("video exceeds the configured duration limit")
	// ErrFormat 表示媒体或工具输出未通过格式校验。
	ErrFormat = errors.New("video could not be verified as a playable MP4")
	// ErrHelper 表示在 PATH 中找不到可执行的媒体工具。
	ErrHelper = errors.New("yt-dlp or ffprobe is unavailable")
	// ErrBackend 表示外部解析服务或网络配置不可用。
	ErrBackend = errors.New("configured video resolver failed")
)

// Reason 把媒体错误映射成固定诊断码，保留原始错误供调用方决定回退和提示。
func Reason(err error) string {
	switch {
	case errors.Is(err, bytelimit.ErrTooLarge):
		return "size_limit"
	case errors.Is(err, ErrDuration):
		return "duration_limit"
	case errors.Is(err, ErrHelper):
		return "helper_missing"
	case errors.Is(err, ErrFormat):
		return "invalid_format"
	case errors.Is(err, network.ErrInvalidURL):
		return "invalid_url"
	case errors.Is(err, ErrBackend):
		return "backend_failed"
	case errors.Is(err, ErrRegionUnavailable):
		return "region_unavailable"
	case errors.Is(err, ErrUnavailable):
		return "unavailable"
	default:
		return diagnostic.Reason(err)
	}
}

// Limits 指定文件字节数和播放时长的上限，两者都应为正值。
type Limits struct {
	Bytes      int64 // 发送目标大小，也是默认取件上限。
	InputBytes int64 // 仅显式启用压缩时可大于 Bytes。
	Quality    int   // 多档候选的短边偏好，零值保持自动选流。
	Duration   time.Duration
}

// Resolver 将一个服务的地址与凭证绑定，禁止从其他行继承令牌。
type Resolver struct{ Endpoint, Token string }

// MaxResolvers 限制每条作品可发送到的外部服务数量。
const MaxResolvers = 3

// Options 保存任务提交时的取件和发送策略快照。
type Options struct {
	Limits         Limits
	Network        network.Options
	Endpoint       string
	Token          string // 仅发送给首个解析服务。
	Backups        []Resolver
	ShowSummary    bool
	BrowserPath    string // 小黑盒浏览器可执行文件的绝对路径，留空自动发现。
	DisableBrowser bool   // 禁止为动态帖子启动本机浏览器。
}

// Info 保存已取得的视频信息，解析失败时可能只有来源网址。
type Info struct {
	Title, Author, URL string
	Duration           time.Duration
}

// File 在下载成功时提供已校验的 MP4 路径，调用方应先检查错误再打开文件。
type File struct {
	Path string
	Info Info
}

// inputLimits 只在最后一次取件放宽字节限制，禁止二次扩大预算。
func (l Limits) inputLimits() Limits {
	if l.Bytes > 0 && l.InputBytes > l.Bytes && l.InputBytes <= 200<<20 {
		l.Bytes = l.InputBytes
	}
	l.InputBytes = 0
	return l
}

// finishInput 接管已验证的输入；文件本来就能发送时保留原件，否则只留下成功的压缩结果。
func finishInput(ctx context.Context, file File, dir string, limits Limits) (File, error) {
	stat, err := os.Stat(file.Path)
	if err == nil && stat.Size() <= limits.Bytes {
		return file, nil
	}
	defer os.Remove(file.Path)
	if err != nil {
		return File{Info: file.Info}, err
	}
	start := time.Now()
	output, err := Compress(ctx, file, dir, limits)
	diagnostic.Record(ctx, "compress", start, Reason(err))
	return output, err
}

// DownloadMP4 将直链内容写到 dir，校验失败时尝试删除临时文件。
func DownloadMP4(ctx context.Context, client *http.Client, info Info, rawURL string, headers http.Header, dir string, limits Limits) (result File, failure error) {
	start := time.Now()
	defer func() { diagnostic.Record(ctx, "download_mp4", start, Reason(failure)) }()
	file := File{Info: info}
	if info.Duration > limits.Duration {
		return file, ErrDuration
	}
	u, err := url.Parse(rawURL)
	if err != nil || rawURL == "" {
		return file, ErrUnavailable
	}
	resp, err := network.Get(ctx, client, u, headers)
	if err != nil {
		return file, ErrUnavailable
	}
	defer resp.Body.Close()
	input := limits.inputLimits()
	if resp.ContentLength > input.Bytes {
		return file, bytelimit.ErrTooLarge
	}
	out, err := os.CreateTemp(dir, "video-*.mp4")
	if err != nil {
		return file, err
	}
	defer func() {
		if file.Path != out.Name() {
			_ = os.Remove(out.Name())
		}
	}()
	copyErr := bytelimit.Copy(out, resp.Body, input.Bytes)
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil {
		return file, errors.Join(copyErr, closeErr)
	}
	file, err = Verify(ctx, file, out.Name(), input)
	if err == nil && input.Bytes > limits.Bytes {
		return finishInput(ctx, file, dir, limits)
	}
	return file, err
}

func mp4Header(name string) bool {
	f, err := os.Open(filepath.Clean(name))
	if err != nil {
		return false
	}
	defer f.Close()
	var first [12]byte
	_, err = io.ReadFull(f, first[:])
	return err == nil && string(first[4:8]) == "ftyp"
}
