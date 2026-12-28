package parser_test

import (
	"context"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/network"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

func TestDownloadPublicVideo(t *testing.T) {
	raw := os.Getenv("VIDEO_TEST_PUBLIC_URL")
	if raw == "" {
		t.Skip("set VIDEO_TEST_PUBLIC_URL to run the public fixture test")
	}
	platform, item, err := parser.NewFactory().GetByURL(raw)
	if err != nil {
		t.Fatal("invalid fixture URL")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 75*time.Second)
	defer cancel()
	maxMiB := int64(20)
	if value := os.Getenv("VIDEO_TEST_MAX_MIB"); value != "" {
		var err error
		maxMiB, err = strconv.ParseInt(value, 10, 64)
		if err != nil || maxMiB < 1 || maxMiB > 200 {
			t.Fatal("VIDEO_TEST_MAX_MIB must be between 1 and 200")
		}
	}
	file, err := platform.Parse(ctx, item, t.TempDir(), video.Options{
		Limits:  video.Limits{Bytes: maxMiB << 20, Duration: 10 * time.Minute},
		Network: network.Options{Proxy: os.Getenv("VIDEO_TEST_PROXY"), DNS: os.Getenv("VIDEO_TEST_DNS")},
	})
	if err != nil {
		t.Fatalf("%s fixture: %v", item.Platform, err)
	}
	if file.Path == "" || file.Info.Duration <= 0 {
		t.Fatal("fixture returned no verified video")
	}
	t.Logf("verified video, duration %v", file.Info.Duration)
}
