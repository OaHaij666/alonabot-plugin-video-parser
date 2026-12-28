package video

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/bytelimit"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/diagnostic"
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
	audioPath := create("audio.mp4", "-f", "lavfi", "-i", "sine=frequency=440", "-c:a", "aac")
	limits := Limits{Bytes: 1 << 20, Duration: time.Second * 2}
	client := &http.Client{Transport: trackTransport{"/video": videoPath, "/audio": audioPath}}
	file, err := Download(ctx, client, Info{}, []Format{
		{URL: "https://media.example/video", Protocol: "https", Ext: "mp4", VCodec: "avc1", ACodec: "none"},
		{URL: "https://media.example/audio", Protocol: "https", Ext: "m4a", VCodec: "none", ACodec: "aac"},
	}, dir, limits)
	if err != nil || file.Path == "" || file.Info.Duration != time.Second {
		t.Fatalf("could not join AVC and AAC tracks %+v, %v", file, err)
	}
	// 使用同一组源轨生成完整 MP4，避免不同编码器的时间基差异干扰选流验证。
	muxed := create("complete.mp4", "-i", videoPath, "-i", audioPath, "-c", "copy")
	checkTracks(t, videoPath, false)
	checkTracks(t, muxed, true)
	checkTracks(t, file.Path, true)
	videoOnly := Format{URL: "https://media.example/video", Protocol: "https", Ext: "mp4", VCodec: "avc1", ACodec: "none", Height: 1080}
	audio := Format{URL: "https://media.example/audio", Protocol: "https", Ext: "m4a", VCodec: "none", ACodec: "aac", Bitrate: 96}
	broken := audio
	broken.URL, broken.Bitrate = "https://media.example/broken", 192
	corrupt := broken
	corrupt.URL = "https://media.example/corrupt"
	complete := Format{URL: "https://media.example/complete", Protocol: "https", Ext: "mp4", VCodec: "avc1", ACodec: "aac", Height: 720}
	mislabeled := complete
	mislabeled.URL, mislabeled.Height = videoOnly.URL, 1440
	for _, tc := range []struct {
		name        string
		formats     []Format
		paths       []string
		audio, fail bool
	}{
		{"complete_first", []Format{videoOnly, audio, complete}, []string{"/complete"}, true, false},
		{"missing_audio", []Format{mislabeled, complete}, []string{"/video", "/complete"}, true, false},
		{"native_silent", []Format{videoOnly}, []string{"/video"}, false, false},
		{"audio_failure", []Format{videoOnly, broken}, []string{"/video", "/broken"}, false, true},
		{"invalid_audio", []Format{videoOnly, corrupt, audio}, []string{"/video", "/corrupt", "/audio"}, true, false},
		{"reuse_video", []Format{videoOnly, broken, audio}, []string{"/video", "/broken", "/audio"}, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var paths []string
			tracks := trackTransport{"/video": videoPath, "/audio": audioPath, "/complete": muxed, "/corrupt": videoPath}
			c := &http.Client{Transport: mediaTransport(func(r *http.Request) (*http.Response, error) {
				paths = append(paths, r.URL.Path)
				return tracks.RoundTrip(r)
			})}
			tmp := t.TempDir()
			got, err := Download(ctx, c, Info{}, tc.formats, tmp, limits)
			if (err != nil) != tc.fail || !slices.Equal(paths, tc.paths) {
				t.Fatalf("requests %v, err %v", paths, err)
			}
			if err == nil {
				checkTracks(t, got.Path, tc.audio)
				if err := os.Remove(got.Path); err != nil {
					t.Fatal(err)
				}
			}
			if entries, err := os.ReadDir(tmp); err != nil || len(entries) != 0 {
				t.Fatalf("temporary tracks left: %v, %v", entries, err)
			}
		})
	}
	t.Run("parallel_reuse", func(t *testing.T) {
		v, a, b := videoOnly, audio, broken
		vs, _ := os.Stat(videoPath)
		as, _ := os.Stat(audioPath)
		v.Size, a.Size, b.Size = vs.Size(), as.Size(), as.Size()
		var videos atomic.Int32
		started := make(chan struct{})
		c := &http.Client{Transport: mediaTransport(func(r *http.Request) (*http.Response, error) {
			switch r.URL.Path {
			case "/video":
				videos.Add(1)
				select {
				case <-started:
				case <-r.Context().Done():
					return nil, r.Context().Err()
				}
			case "/broken":
				close(started)
			}
			return trackTransport{"/video": videoPath, "/audio": audioPath}.RoundTrip(r)
		})}
		tmp := t.TempDir()
		got, err := Download(ctx, c, Info{}, []Format{v, b, a}, tmp, limits)
		if err != nil || videos.Load() != 1 {
			t.Fatalf("video requests %d, err %v", videos.Load(), err)
		}
		checkTracks(t, got.Path, true)
		if entries, err := os.ReadDir(tmp); err != nil || len(entries) != 1 {
			t.Fatal("leaked tracks")
		}
	})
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

type mediaTransport func(*http.Request) (*http.Response, error)

func (fn mediaTransport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

// checkTracks 对源文件和输出使用相同探测条件，允许一个视频帧和 AAC 封装延迟。
func checkTracks(t *testing.T, path string, wantAudio bool) {
	t.Helper()
	data, err := exec.CommandContext(t.Context(), "ffprobe", "-v", "error", "-show_entries", "stream=codec_name,duration", "-of", "json", path).Output()
	if err != nil {
		t.Fatal(err)
	}
	var probe struct {
		Streams []struct {
			Codec    string `json:"codec_name"`
			Duration string `json:"duration"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		t.Fatal(err)
	}
	var codecs []string
	for _, stream := range probe.Streams {
		d, err := time.ParseDuration(stream.Duration + "s")
		if err != nil || d < 950*time.Millisecond || d > 1050*time.Millisecond {
			t.Fatalf("duration mismatch: %s", data)
		}
		codecs = append(codecs, stream.Codec)
	}
	if !slices.Contains(codecs, "h264") || slices.Contains(codecs, "aac") != wantAudio {
		t.Fatalf("unexpected tracks: %s", data)
	}
}

// 使用请求携带的截止时间验证预留和早退后的预算归还，不依赖真实网络或定时等待。
func TestDownloadBudget(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	deadline, _ := ctx.Deadline()
	var deadlines []time.Time
	client := &http.Client{Transport: mediaTransport(func(r *http.Request) (*http.Response, error) {
		d, ok := r.Context().Deadline()
		if !ok {
			t.Fatal("download without deadline")
		}
		deadlines = append(deadlines, d)
		return nil, context.DeadlineExceeded
	})}
	formats := []Format{{URL: "https://media.example/first", Protocol: "https", Ext: "mp4", ACodec: "aac"}, {URL: "https://media.example/next", Protocol: "https", Ext: "mp4", ACodec: "aac"}}
	limits := Limits{Bytes: 1 << 20, Duration: time.Minute}
	_, err := Download(ctx, client, Info{}, formats, t.TempDir(), limits)
	if !errors.Is(err, context.DeadlineExceeded) || len(deadlines) != 2 || !deadlines[0].Before(deadlines[1]) || !deadlines[1].Before(deadline) || ctx.Err() != nil {
		t.Fatalf("unexpected deadlines %v, %v", deadlines, err)
	}
	cancel()
	if _, err := Download(ctx, client, Info{}, formats, t.TempDir(), limits); !errors.Is(err, context.Canceled) || len(deadlines) != 2 {
		t.Fatalf("download continued after cancellation: %v", err)
	}
}

func TestShortBudgetIsNotFragmented(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	attempt, stop := attemptContext(ctx, true)
	defer stop()
	deadline, _ := ctx.Deadline()
	if got, ok := attempt.Deadline(); !ok || !got.Equal(deadline) {
		t.Fatal("short remaining budget was divided again")
	}
}

func TestExhaustedDownloadBudget(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	c := &http.Client{Transport: mediaTransport(func(r *http.Request) (*http.Response, error) { <-r.Context().Done(); return nil, r.Context().Err() })}
	_, err := Download(ctx, c, Info{}, []Format{{URL: "https://media.example/video", Protocol: "https", Ext: "mp4"}}, t.TempDir(), Limits{Bytes: 1 << 20, Duration: time.Minute})
	if !errors.Is(err, ErrDownloadBudget) || Reason(err) != "timeout" {
		t.Fatalf("unexpected result %v", err)
	}
}

func TestParallelTrackCancel(t *testing.T) {
	for _, oversize := range []string{"/video", "/audio"} {
		t.Run(oversize, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			ready := make(chan struct{})
			stopped := make(chan struct{})
			client := &http.Client{Transport: mediaTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Path == oversize {
					select {
					case <-ready:
					case <-ctx.Done():
						return nil, ctx.Err()
					}
					return &http.Response{StatusCode: 200, Body: http.NoBody, ContentLength: 101}, nil
				}
				close(ready)
				<-r.Context().Done()
				close(stopped)
				return nil, r.Context().Err()
			})}
			tmp := t.TempDir()
			_, err := Download(ctx, client, Info{}, []Format{
				{URL: "https://media.example/video", Protocol: "https", Ext: "mp4", VCodec: "avc1", ACodec: "none", Size: 100},
				{URL: "https://media.example/audio", Protocol: "https", Ext: "m4a", VCodec: "none", ACodec: "aac", Size: 100},
			}, tmp, Limits{Bytes: 200, Duration: time.Minute})
			if !errors.Is(err, bytelimit.ErrTooLarge) || ctx.Err() != nil {
				t.Fatalf("expected prompt size failure: %v", err)
			}
			select {
			case <-stopped:
			default:
				t.Fatal("other track not joined")
			}
			if entries, err := os.ReadDir(tmp); err != nil || len(entries) != 0 {
				t.Fatal("leaked tracks")
			}
		})
	}
}

func TestQualityPreference(t *testing.T) {
	// 用请求的第一个候选判断实际选择，不需要联网或本地媒体工具。
	for _, tc := range []struct {
		name    string
		quality int
		limit   int64
		single  bool
		want    string
	}{
		{"auto", 0, 100, false, "/portrait"}, {"landscape", 720, 100, false, "/landscape"}, {"portrait", 1080, 100, false, "/portrait"}, {"gap", 600, 100, false, "/small"}, {"oversize", 720, 50, false, "/small"}, {"only_higher", 360, 100, false, "/small"}, {"single", 360, 100, true, "/portrait"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var first string
			c := &http.Client{Transport: mediaTransport(func(r *http.Request) (*http.Response, error) {
				if first == "" {
					first = r.URL.Path
				}
				return nil, ErrUnavailable
			})}
			formats := []Format{
				{URL: "https://media.example/portrait", Protocol: "https", Ext: "mp4", VCodec: "avc1", ACodec: "aac", Height: 1920, Width: 1080, Size: 90},
				{URL: "https://media.example/landscape", Protocol: "https", Ext: "mp4", VCodec: "avc1", ACodec: "aac", Height: 720, Width: 1280, Size: 70},
				{URL: "https://media.example/small", Protocol: "https", Ext: "mp4", VCodec: "avc1", ACodec: "aac", Height: 854, Width: 480, Size: 40},
			}
			if tc.single {
				formats = formats[:1]
			}
			_, _ = Download(t.Context(), c, Info{}, formats, t.TempDir(), Limits{Quality: tc.quality, Bytes: tc.limit, Duration: time.Minute})
			if first != tc.want {
				t.Fatalf("first=%s, want=%s", first, tc.want)
			}
		})
	}
}

func TestOversizedAudioCanEnterCompressionPass(t *testing.T) {
	calls := 0
	client := &http.Client{Transport: mediaTransport(func(r *http.Request) (*http.Response, error) { return nil, ErrUnavailable })}
	ctx := diagnostic.WithObserver(diagnostic.Start(t.Context(), "fixture"), func(_, stage, reason string) {
		if stage == "download_direct" {
			calls++
		}
	})
	_, _ = Download(ctx, client, Info{}, []Format{
		{URL: "https://media.example/video", Protocol: "https", Ext: "mp4", VCodec: "avc1", ACodec: "none", Size: 8},
		{URL: "https://media.example/audio", Protocol: "https", Ext: "m4a", VCodec: "none", ACodec: "aac", Size: 12},
	}, t.TempDir(), Limits{Bytes: 10, InputBytes: 30, Duration: time.Minute})
	if calls != 1 {
		t.Fatalf("expected one expanded input attempt, got %d", calls)
	}
}
