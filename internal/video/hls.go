package video

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/bytelimit"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/network"
)

// downloadHLS handles clear, complete MPEG-TS VOD playlists. Each segment goes
// through the same address and byte limits as a progressive download.
func (a *access) downloadHLS(ctx context.Context, file File, format Format, dir string, limits Limits) (File, error) {
	u, err := url.Parse(format.URL)
	if err != nil {
		return file, ErrUnavailable
	}
	headers := extractorHeaders(format.Headers)
	segments, duration, err := a.hlsSegments(ctx, u, headers)
	if err != nil {
		return file, err
	}
	if duration > limits.Duration.Seconds() {
		return file, ErrDuration
	}
	staged, err := os.CreateTemp(dir, "segments-*.ts")
	if err != nil {
		return file, err
	}
	defer staged.Close()
	defer os.Remove(staged.Name())
	remaining := limits.Bytes
	for _, segment := range segments {
		before, err := staged.Seek(0, io.SeekCurrent)
		if err != nil {
			return file, err
		}
		if err := a.hlsCopy(ctx, staged, segment, headers, remaining); err != nil {
			return file, err
		}
		after, err := staged.Seek(0, io.SeekCurrent)
		if err != nil {
			return file, err
		}
		remaining -= after - before
	}
	if err := staged.Close(); err != nil {
		return file, err
	}
	out, err := os.CreateTemp(dir, "hls-*.mp4")
	if err != nil {
		return file, err
	}
	defer func() {
		if file.Path != out.Name() {
			_ = os.Remove(out.Name())
		}
	}()
	if err := out.Close(); err != nil {
		return file, err
	}
	if err := RunHelper(ctx, dir, "ffmpeg", nil, "-nostdin", "-v", "error", "-max_alloc", "67108864", "-y", "-protocol_whitelist", "file", "-f", "mpegts", "-i", filepath.Base(staged.Name()), "-map", "0:v:0", "-map", "0:a:0?", "-map_metadata", "-1", "-map_chapters", "-1", "-c", "copy", "-fs", strconv.FormatInt(limits.Bytes+1, 10), "-movflags", "+faststart", filepath.Base(out.Name())); err != nil {
		return file, errors.Join(ErrFormat, err)
	}
	file, err = Verify(ctx, file, out.Name(), limits)
	return file, err
}

func (a *access) hlsSegments(ctx context.Context, u *url.URL, headers http.Header) ([]*url.URL, float64, error) {
	resp, err := network.Get(ctx, a.client, u, headers)
	if err != nil {
		return nil, 0, ErrUnavailable
	}
	defer resp.Body.Close()
	var data bytes.Buffer
	if err := bytelimit.Copy(&data, resp.Body, maxPlaylistBytes); err != nil {
		return nil, 0, err
	}
	return parseHLS(&data, resp.Request.URL)
}

func parseHLS(body io.Reader, base *url.URL) ([]*url.URL, float64, error) {
	lines := bufio.NewScanner(body)
	if !lines.Scan() || strings.TrimSpace(lines.Text()) != "#EXTM3U" {
		return nil, 0, ErrFormat
	}
	var segments []*url.URL
	var duration, pending float64
	ended := false
	for lines.Scan() {
		line := strings.TrimSpace(lines.Text())
		switch {
		case line == "":
		case ended:
			return nil, 0, ErrFormat
		case line == "#EXT-X-ENDLIST":
			ended = true
		case strings.HasPrefix(line, "#EXT-X-KEY:") && line != "#EXT-X-KEY:METHOD=NONE", strings.HasPrefix(line, "#EXT-X-STREAM-INF:"), strings.HasPrefix(line, "#EXT-X-MAP:"), strings.HasPrefix(line, "#EXT-X-BYTERANGE:"):
			return nil, 0, ErrFormat
		case strings.HasPrefix(line, "#EXTINF:"):
			value, _, _ := strings.Cut(strings.TrimPrefix(line, "#EXTINF:"), ",")
			seconds, err := strconv.ParseFloat(value, 64)
			if err != nil || !(seconds > 0 && seconds <= maxSegmentSeconds) || pending != 0 {
				return nil, 0, ErrFormat
			}
			pending = seconds
		case strings.HasPrefix(line, "#"):
		default:
			segment, err := base.Parse(line)
			if err != nil || network.CheckURL(segment) != nil || pending == 0 || len(segments) >= maxSegments {
				return nil, 0, ErrFormat
			}
			segments = append(segments, segment)
			duration += pending
			pending = 0
		}
	}
	if lines.Err() != nil || !ended || len(segments) == 0 || pending != 0 {
		return nil, 0, ErrFormat
	}
	return segments, duration, nil
}

func (a *access) hlsCopy(ctx context.Context, dst io.Writer, segment *url.URL, headers http.Header, limit int64) error {
	resp, err := network.Get(ctx, a.client, segment, headers)
	if err != nil {
		return ErrUnavailable
	}
	defer resp.Body.Close()
	if limit < 188 || resp.ContentLength > limit {
		return bytelimit.ErrTooLarge
	}
	var packet [188]byte
	if _, err := io.ReadFull(resp.Body, packet[:]); err != nil || packet[0] != 0x47 {
		return ErrFormat
	}
	if _, err := dst.Write(packet[:]); err != nil {
		return err
	}
	return bytelimit.Copy(dst, resp.Body, limit-int64(len(packet)))
}
