package video

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/safehttp"
)

func TestExtractorMetadata(t *testing.T) {
	const sample = `{"title":"Title","uploader":null,"channel":"Channel","duration":1.25,"is_live":null,"formats":[{"url":"https://media.example/video","protocol":"https","ext":"mp4","vcodec":"avc1.64001F","acodec":"mp4a.40.2","tbr":1000,"height":720,"filesize":null,"http_headers":{"User-Agent":"helper","Cookie":"secret","Authorization":"secret","Referer":"https://www.example.org/page?secret=token"}}]}`
	var meta extractorInfo
	if err := json.Unmarshal([]byte(sample), &meta); err != nil {
		t.Fatal(err)
	}
	if meta.Seconds.String() != "1.25" || len(meta.Formats) != 1 {
		t.Fatalf("unexpected parsed metadata %+v", meta)
	}
	f := meta.Formats[0]
	if !f.direct() || !avc(f.VCodec) || !aac(f.ACodec) {
		t.Fatalf("expected direct AVC/AAC, got %+v", f)
	}
	if want := (http.Header{"User-Agent": {"helper"}, "Referer": {"https://www.example.org/"}}); len(f.Headers) != len(want) || f.Headers.Get("User-Agent") != want.Get("User-Agent") || f.Headers.Get("Referer") != want.Get("Referer") {
		t.Fatalf("unexpected forwarded headers %v", f.Headers)
	}
}

func TestExtractorBilibiliPage(t *testing.T) {
	l, ok := link.Parse("https://www.bilibili.com/video/BV1GJ411x7h7?p=2&spm_id_from=123")
	if !ok {
		t.Fatal("could not recognize test video link")
	}
	a := access{}
	got, err := a.extractorURL(context.Background(), l)
	if want := "https://www.bilibili.com/video/BV1GJ411x7h7?p=2"; err != nil || got != want {
		t.Fatalf("extractorURL() = %q, %v; want %q", got, err, want)
	}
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
		if err := runHelper(ctx, dir, "ffmpeg", nil, append(append([]string{"-nostdin", "-v", "error"}, args...), "-t", "1", path)...); err != nil {
			t.Fatalf("could not generate %s: %v", name, err)
		}
		return path
	}
	videoPath := create("video.mp4", "-f", "lavfi", "-i", "color=red:s=32x32:r=24", "-c:v", "libx264")
	audioPath := create("audio.mp4", "-f", "lavfi", "-i", "anullsrc", "-c:a", "aac")
	limits := Limits{Bytes: 1 << 20, Duration: time.Second * 2}
	file, err := mergeMP4(ctx, File{}, dir, videoPath, audioPath, limits)
	if err != nil || file.Path == "" || file.Info.Duration != time.Second {
		t.Fatalf("could not join AVC and AAC tracks %+v, %v", file, err)
	}
	if _, err := verify(ctx, File{}, file.Path, Limits{Bytes: 1, Duration: limits.Duration}); !errors.Is(err, safehttp.ErrTooLarge) {
		t.Fatalf("verification with byte limit returned %v", err)
	}
	if _, err := verify(ctx, File{}, file.Path, Limits{Bytes: limits.Bytes, Duration: 500 * time.Millisecond}); !errors.Is(err, ErrDuration) {
		t.Fatalf("verification with duration limit returned %v", err)
	}
	if _, err := verify(ctx, File{}, audioPath, limits); !errors.Is(err, ErrFormat) {
		t.Fatalf("verification of audio-only MP4 returned %v", err)
	}
	bad := filepath.Join(dir, "bogus.mp4")
	if err := os.WriteFile(bad, []byte("\x00\x00\x00\x14ftypisom fake MP4"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := verify(ctx, File{}, bad, limits); !errors.Is(err, ErrFormat) {
		t.Fatalf("verification of fake MP4 returned %v", err)
	}
}
