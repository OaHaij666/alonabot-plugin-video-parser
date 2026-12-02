package video

import (
	"context"
	"io"
	"os"
	"strconv"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/safehttp"
)

// tiktokMP4 keeps the page and media requests in the same yt-dlp session.
// Only a progressive HTTPS MP4 can be written to the bounded output file.
func (a *access) tiktokMP4(ctx context.Context, file File, page, dir string, limits Limits) (File, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	proxy, err := safehttp.Proxy(ctx, a.operatorProxy, a.dnsOverHTTPS)
	if err != nil {
		return file, ErrBackend
	}
	args := []string{
		"--ignore-config", "--no-plugin-dirs", "--no-remote-components", "--no-js-runtimes", "--no-cache-dir",
		"--no-playlist", "--playlist-items", "1", "--no-progress", "--no-warnings", "--downloader", "native",
		"--socket-timeout", "12", "--retries", "0", "--extractor-retries", "0", "--proxy", proxy,
		"--use-extractors", exactExtractorNames("tiktok"),
		"--format", "best[protocol=https][ext=mp4][vcodec^=h264][acodec^=aac]/best[protocol=https][ext=mp4][vcodec^=avc][acodec^=mp4a]",
		"--max-filesize", strconv.FormatInt(limits.Bytes, 10), "--output", "-",
	}
	out, err := os.CreateTemp(dir, "tiktok-*.mp4")
	if err != nil {
		return file, err
	}
	defer func() {
		if file.Path != out.Name() {
			_ = os.Remove(out.Name())
		}
	}()
	writer := &limitedVideoOutput{dst: out, remaining: limits.Bytes, stop: cancel}
	err = runHelper(ctx, dir, "yt-dlp", writer, append(args, "--", page)...)
	closeErr := out.Close()
	if writer.overflow {
		return file, safehttp.ErrTooLarge
	}
	if err != nil {
		return file, err
	}
	if closeErr != nil {
		return file, closeErr
	}
	file, err = verify(ctx, file, out.Name(), limits)
	return file, err
}

type limitedVideoOutput struct {
	dst       io.Writer
	remaining int64
	stop      context.CancelFunc
	overflow  bool
}

func (w *limitedVideoOutput) Write(p []byte) (int, error) {
	if int64(len(p)) > w.remaining {
		w.overflow = true
		w.stop()
		return 0, safehttp.ErrTooLarge
	}
	n, err := w.dst.Write(p)
	w.remaining -= int64(n)
	return n, err
}
