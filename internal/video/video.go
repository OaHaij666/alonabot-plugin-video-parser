// Package video resolves and stages public videos for upload to AlonaBot.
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

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/safehttp"
)

var (
	ErrPlatformPending = errors.New("video parsing is not implemented for this platform")
	ErrUnavailable     = errors.New("source did not provide a playable video")
	ErrDuration        = errors.New("video exceeds the configured duration limit")
	ErrFormat          = errors.New("video could not be verified as a playable MP4")
	ErrHelper          = errors.New("yt-dlp or ffprobe is unavailable")
	ErrBackend         = errors.New("configured video resolver failed")
)

type Limits struct {
	Bytes    int64
	Duration time.Duration
}

type Options struct {
	Limits       Limits
	Proxy        string
	DNSOverHTTPS string
	Endpoint     string
	Token        string
}

type Info struct {
	Title, Author, URL string
	Duration           time.Duration
}

type File struct {
	Path string
	Info Info
}

func DownloadMP4(ctx context.Context, client *http.Client, info Info, rawURL string, headers http.Header, dir string, limits Limits) (File, error) {
	file := File{Info: info}
	if info.Duration > limits.Duration {
		return file, ErrDuration
	}
	u, err := url.Parse(rawURL)
	if err != nil || rawURL == "" {
		return file, ErrUnavailable
	}
	resp, err := safehttp.Get(ctx, client, u, headers)
	if err != nil {
		return file, ErrUnavailable
	}
	defer resp.Body.Close()
	if resp.ContentLength > limits.Bytes {
		return file, safehttp.ErrTooLarge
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
	copyErr := safehttp.Copy(out, resp.Body, limits.Bytes)
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil {
		return file, errors.Join(copyErr, closeErr)
	}
	file, err = Verify(ctx, file, out.Name(), limits)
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
