package video

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/bytelimit"
)

type trackTransport map[string]string

func (tracks trackTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	src, err := os.Open(tracks[req.URL.Path])
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: 200, Body: src, ContentLength: -1}, nil
}

func TestProbeAndRemuxLocalMP4(t *testing.T) {
	for _, helper := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(helper); err != nil {
			t.Skipf("%s not installed", helper)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	dir := t.TempDir()
	create := func(name string, args ...string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := RunHelper(ctx, dir, "ffmpeg", nil, append(append([]string{"-nostdin", "-v", "error"}, args...), "-t", "1", path)...); err != nil {
			t.Fatalf("could not generate %s: %v", name, err)
		}
		return path
	}
	videoPath := create("video.mp4", "-f", "lavfi", "-i", "color=red:s=32x32:r=24", "-c:v", "libx264")
	audioPath := create("audio.mp4", "-f", "lavfi", "-i", "anullsrc", "-c:a", "aac")
	limits := Limits{Bytes: 1 << 20, Duration: time.Second * 2}
	client := &http.Client{Transport: trackTransport{"/video": videoPath, "/audio": audioPath}}
	file, err := Download(ctx, client, Info{}, []Format{
		{URL: "https://media.example/video", Protocol: "https", Ext: "mp4", VCodec: "avc1", ACodec: "none"},
		{URL: "https://media.example/audio", Protocol: "https", Ext: "m4a", VCodec: "none", ACodec: "aac"},
	}, dir, limits)
	if err != nil || file.Path == "" || file.Info.Duration != time.Second {
		t.Fatalf("could not join AVC and AAC tracks %+v, %v", file, err)
	}
	if _, err := Verify(ctx, File{}, file.Path, Limits{Bytes: 1, Duration: limits.Duration}); !errors.Is(err, bytelimit.ErrTooLarge) {
		t.Fatalf("verification with byte limit returned %v", err)
	}
	if _, err := Verify(ctx, File{}, file.Path, Limits{Bytes: limits.Bytes, Duration: 500 * time.Millisecond}); !errors.Is(err, ErrDuration) {
		t.Fatalf("verification with duration limit returned %v", err)
	}
	if _, err := Verify(ctx, File{}, audioPath, limits); !errors.Is(err, ErrFormat) {
		t.Fatalf("verification of audio-only MP4 returned %v", err)
	}
	bad := filepath.Join(dir, "bogus.mp4")
	if err := os.WriteFile(bad, []byte("\x00\x00\x00\x14ftypisom fake MP4"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Verify(ctx, File{}, bad, limits); !errors.Is(err, ErrFormat) {
		t.Fatalf("verification of fake MP4 returned %v", err)
	}
}
