package parser_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

// sampleResult 只保留可公开的比较字段，不持有完整配置、地址、标题或工具输出。
type sampleResult struct {
	Platform   string   `json:"platform"`
	Network    string   `json:"network"`
	DNS        string   `json:"dns"`
	MaxMiB     int64    `json:"max_mib"`
	Timeout    int      `json:"timeout_seconds"`
	MaxSeconds int64    `json:"max_duration_seconds"`
	Status     string   `json:"status"`
	Elapsed    int64    `json:"elapsed_ms"`
	Stage      string   `json:"failure_stage,omitempty"`
	Reason     string   `json:"reason,omitempty"`
	Failures   []string `json:"failed_steps,omitempty"`
	Resolution string   `json:"resolution,omitempty"`
	Video      string   `json:"video_codec,omitempty"`
	Audio      string   `json:"audio_codec,omitempty"`
	Duration   float64  `json:"duration_seconds,omitempty"`
	Bytes      int64    `json:"bytes,omitempty"`
}

// probe 只检查插件已经验证的本地 MP4，独立复核不占下载预算。
func (r *sampleResult) probe(ctx context.Context, path string) bool {
	var meta struct {
		Format struct {
			Duration float64 `json:"duration,string"`
			Size     int64   `json:"size,string"`
		}
		Streams []struct {
			Codec         string `json:"codec_name"`
			Width, Height int
			Disposition   struct {
				Cover int `json:"attached_pic"`
			}
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if video.HelperJSON(ctx, filepath.Dir(path), "ffprobe", 1<<20, &meta,
		"-v", "error", "-protocol_whitelist", "file", "-f", "mp4", "-enable_drefs", "0", "-use_absolute_path", "0",
		"-show_entries", "stream=codec_name,width,height:stream_disposition=attached_pic:format=size,duration",
		"-of", "json", "-i", path) != nil {
		return false
	}
	r.Duration, r.Bytes, r.Audio = meta.Format.Duration, meta.Format.Size, "none"
	for _, s := range meta.Streams {
		if s.Disposition.Cover != 0 {
			continue
		}
		switch s.Codec {
		case "h264":
			r.Video = s.Codec
			r.Resolution = fmt.Sprintf("%dx%d", s.Width, s.Height)
		case "aac":
			r.Audio = s.Codec
		}
	}
	return r.Bytes > 0 && r.Duration > 0 && r.Video != ""
}

func markdown(results []sampleResult) string {
	var b strings.Builder
	b.WriteString("|平台|网络/DNS|MiB/超时秒/时长秒|结果|耗时 ms|失败阶段|原因|分辨率|视频/音频|秒|字节|失败步骤（含回退）|\n|---|---|---|---|---:|---|---|---|---|---:|---:|---|\n")
	for _, r := range results {
		media := "—|—|—|—"
		if r.Status == "success" {
			media = fmt.Sprintf("%s|%s/%s|%.3f|%d", r.Resolution, r.Video, r.Audio, r.Duration, r.Bytes)
		}
		fmt.Fprintf(&b, "|%s|%s/%s|%d/%d/%d|%s|%d|%s|%s|%s|%s|\n",
			r.Platform, r.Network, r.DNS, r.MaxMiB, r.Timeout, r.MaxSeconds, r.Status,
			r.Elapsed, r.Stage, r.Reason, media, strings.Join(r.Failures, " → "))
	}
	return b.String()
}

func writeReports(t *testing.T, results []sampleResult) {
	dir := os.Getenv("VIDEO_TEST_REPORT_DIR")
	var err error
	if dir == "" {
		dir, err = os.MkdirTemp("", "video-report-*")
	} else {
		err = os.MkdirAll(dir, 0700)
	}
	if err != nil {
		t.Fatal("cannot create report directory")
	}
	data, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		t.Fatal("cannot encode report")
	}
	for name, body := range map[string][]byte{"report.json": append(data, '\n'), "report.md": []byte(markdown(results))} {
		f, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			t.Fatal("cannot create report; use an empty directory")
		}
		_, err = f.Write(body)
		if f.Close() != nil || err != nil {
			t.Fatal("cannot write report")
		}
	}
	t.Logf("reports: %s", dir)
}

func TestPublicSamplesOffline(t *testing.T) {
	f := parser.NewFactory()
	for name, raw := range publicSamples {
		p, _, err := f.GetByURL(raw)
		if err != nil || p.Name() != name {
			t.Errorf("%s fixture no longer matches", name)
		}
	}
}
