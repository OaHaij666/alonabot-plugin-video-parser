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
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/diagnostic"
)

func TestCompressMP4(t *testing.T) {
	for _, name := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skipf("%s not installed", name)
		}
	}
	for _, withAudio := range []bool{false, true} {
		name := "silent"
		if withAudio {
			name = "sound"
		}
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			dir := t.TempDir()
			path := filepath.Join(dir, "source.mp4")
			args := []string{"-nostdin", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=320x240:rate=25"}
			if withAudio {
				args = append(args, "-f", "lavfi", "-i", "sine=frequency=440", "-c:a", "aac")
			}
			args = append(args, "-c:v", "libx264", "-threads", "1", "-crf", "8", "-t", "4", path)
			if err := RunHelper(ctx, dir, "ffmpeg", nil, args...); err != nil {
				t.Fatal(err)
			}
			limits := Limits{InputBytes: 8 << 20, Bytes: 160 << 10, Duration: 10 * time.Second}
			src, err := Verify(ctx, File{Info: Info{Title: "test"}}, path, Limits{Bytes: limits.InputBytes, Duration: limits.Duration})
			if err != nil {
				t.Fatal(err)
			}
			st, err := os.Stat(src.Path)
			if err != nil || st.Size() <= limits.Bytes {
				t.Fatalf("source not oversized: %v", err)
			}
			target := t.TempDir()
			got, err := Compress(ctx, src, target, limits)
			if err != nil {
				t.Fatal(err)
			}
			st, err = os.Stat(got.Path)
			if err != nil || st.Size() > limits.Bytes || got.Info.Title != src.Info.Title {
				t.Fatalf("invalid output: %v", err)
			}
			tr, err := probeTracks(ctx, got.Path)
			if err != nil || (tr.audio > 0) != withAudio || (tr.video-4*time.Second).Abs() > 250*time.Millisecond {
				t.Fatalf("unexpected tracks: %+v, %v", tr, err)
			}
			if err := RunHelper(ctx, target, "ffmpeg", nil, append(append([]string{"-nostdin", "-v", "error", "-xerror"}, mp4Input()...), "-i", got.Path, "-f", "null", "-")...); err != nil {
				t.Fatal("compressed MP4 did not decode")
			}
			// 小档位可以直发时，不能优先取大档位再压缩。
			inputStat, err := os.Stat(src.Path)
			if err != nil {
				t.Fatal(err)
			}
			c := &http.Client{Transport: trackTransport{"/large": src.Path, "/small": got.Path}}
			big := Format{Protocol: "https", URL: "https://media.example/large", Ext: "mp4", VCodec: "avc1", Height: 1080, Size: inputStat.Size()}
			small := big
			small.URL, small.Height, small.Size = "https://media.example/small", 360, st.Size()
			var encoded bool
			observed := diagnostic.WithObserver(diagnostic.Start(ctx, "fixture"), func(_, stage, _ string) {
				if stage == "encode" {
					encoded = true
				}
			})
			if _, err := Download(observed, c, Info{}, []Format{big, small}, t.TempDir(), limits); err != nil || encoded {
				t.Fatalf("unnecessary encoding: %v", err)
			}
			if _, err := Download(observed, c, Info{}, []Format{big}, t.TempDir(), limits); err != nil || !encoded {
				t.Fatalf("compression not reached: %v", err)
			}
			normal := limits
			normal.InputBytes = 0
			if _, err := DownloadMP4(ctx, c, Info{}, big.URL, nil, t.TempDir(), normal); !errors.Is(err, bytelimit.ErrTooLarge) {
				t.Fatalf("default size limit: %v", err)
			}
			// 输入时长与真实时长不符，必须丢弃已编码的文件。
			failed := t.TempDir()
			src.Info.Duration += time.Second
			if f, err := Compress(ctx, src, failed, limits); !errors.Is(err, ErrFormat) || f.Path != "" {
				t.Fatal("accepted duration mismatch")
			}
			// 输出已写入但尚未复核时取消，仍须回收文件并释放压缩槽。
			src.Info.Duration -= time.Second
			interrupted, stop := context.WithCancel(ctx)
			defer stop()
			interrupted = diagnostic.WithObserver(diagnostic.Start(interrupted, "fixture"), func(_, stage, reason string) {
				if stage == "encode" && reason == "ok" {
					stop()
				}
			})
			if f, err := Compress(interrupted, src, failed, limits); !errors.Is(err, context.Canceled) || f.Path != "" {
				t.Fatalf("cancel after encode: %v", err)
			}
			if entries, err := os.ReadDir(failed); err != nil || len(entries) != 0 {
				t.Fatal("failed output not cleaned")
			}
			if _, err := os.Stat(src.Path); err != nil {
				t.Fatal("source unexpectedly removed")
			}
		})
	}
}

func TestCompressionBounds(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "input.mp4")
	if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	file := File{Path: path, Info: Info{Duration: time.Second}}
	limits := Limits{Bytes: 1, InputBytes: 300 << 20, Duration: time.Minute}
	if err := os.Truncate(path, 200<<20+1); err != nil {
		t.Fatal(err)
	}
	if _, err := Compress(t.Context(), file, dir, limits); !errors.Is(err, bytelimit.ErrTooLarge) {
		t.Fatalf("hard limit: %v", err)
	}
	if err := os.Truncate(path, 10); err != nil {
		t.Fatal(err)
	}
	limits.InputBytes = 9
	if _, err := Compress(t.Context(), file, dir, limits); !errors.Is(err, bytelimit.ErrTooLarge) {
		t.Fatalf("input limit: %v", err)
	}
	limits.InputBytes = 10
	compressionSlot <- struct{}{}
	defer func() { <-compressionSlot }()
	ctx, cancel := context.WithTimeoutCause(t.Context(), 50*time.Millisecond, ErrDownloadBudget)
	defer cancel()
	if _, err := Compress(ctx, file, dir, limits); !errors.Is(err, ErrDownloadBudget) {
		t.Fatalf("slot wait: %v", err)
	}
	out, err := os.CreateTemp(dir, "out-*")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	w := compressionWriter{file: out, left: 4, stop: stop}
	if _, err := w.Write([]byte("1234")); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("5")); !errors.Is(err, bytelimit.ErrTooLarge) || ctx.Err() == nil {
		t.Fatal("write exceeded disk limit")
	}
	if st, err := out.Stat(); err != nil || st.Size() != 4 {
		t.Fatal("output limit not enforced")
	}
}
