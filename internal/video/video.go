// Package video resolves and stages public videos for upload to AlonaBot.
package video

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/preview"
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

type Engine struct{}

func New() *Engine { return &Engine{} }

const maxPage = 4 << 20

// Fetch downloads one playable video into a caller-owned private directory.
func (e *Engine) Fetch(ctx context.Context, item link.Link, dir string, opts Options) (File, error) {
	if !item.CanResolve() {
		return File{}, ErrPlatformPending
	}
	info := Info{URL: item.SafeURL()}
	access, err := newAccess(ctx, opts.Proxy, opts.DNSOverHTTPS)
	if err != nil {
		return File{Info: info}, ErrBackend
	}
	defer access.close()
	return access.fetch(ctx, item, info, dir, opts)
}

func (a *access) fetch(ctx context.Context, item link.Link, info Info, dir string, opts Options) (File, error) {
	var resolverErr error
	if opts.Endpoint != "" {
		// A slow resolver should leave time for the built-in paths.
		resolverCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		resolved, err := a.resolve(resolverCtx, item, opts)
		cancel()
		resolverErr = err
		if err == nil {
			info = metadata(info, resolved)
			file, err := a.download(ctx, info, resolved.MediaURL, nil, dir, opts.Limits)
			if err == nil || errors.Is(err, ErrDuration) || errors.Is(err, safehttp.ErrTooLarge) {
				return file, err
			}
			resolverErr = err
		}
		if ctx.Err() != nil {
			return File{Info: info}, ctx.Err()
		}
	}
	if item.Platform == "douyin" {
		if resolved, err := a.douyinPreview(ctx, item); err == nil {
			info = metadata(info, resolved)
			headers := http.Header{"Referer": {"https://www.iesdouyin.com/"}, "User-Agent": {douyinMobileAgent}}
			file, err := a.download(ctx, info, resolved.MediaURL, headers, dir, opts.Limits)
			if err == nil || errors.Is(err, ErrDuration) || errors.Is(err, safehttp.ErrTooLarge) || errors.Is(err, ErrHelper) {
				return file, err
			}
		} else {
			info = metadata(info, resolved)
		}
	}
	var extractorErr error
	if supportsExtractor(item.Platform) {
		file, err := a.extract(ctx, item, info, dir, opts)
		if err == nil || errors.Is(err, ErrDuration) || errors.Is(err, safehttp.ErrTooLarge) {
			return file, err
		}
		info, extractorErr = file.Info, err
	}
	if ctx.Err() != nil {
		return File{Info: info}, ctx.Err()
	}
	resolved, referer, err := a.page(ctx, item)
	info = metadata(info, resolved)
	if err != nil {
		for _, failure := range []error{ErrHelper, ErrFormat, ErrBackend} {
			if errors.Is(extractorErr, failure) {
				return File{Info: info}, failure
			}
		}
		if errors.Is(resolverErr, ErrHelper) || errors.Is(resolverErr, ErrFormat) {
			return File{Info: info}, resolverErr
		}
		if resolverErr != nil {
			return File{Info: info}, ErrBackend
		}
		return File{Info: info}, ErrUnavailable
	}
	headers := http.Header{"Referer": {referer}}
	return a.download(ctx, info, resolved.MediaURL, headers, dir, opts.Limits)
}

func (a *access) page(ctx context.Context, item link.Link) (preview.Result, string, error) {
	if item.Platform == "zhihu" {
		if endpoint := preview.ZhihuVideoAPI(item.URL); endpoint != nil {
			result, referer, err := a.readPage(ctx, endpoint)
			if err == nil {
				return result, referer, nil
			}
		}
	}
	var headers http.Header
	if item.Platform == "kuaishou" {
		headers = http.Header{"User-Agent": {"Mozilla/5.0 (Linux; Android 14) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36"}}
	}
	return a.readPageWithHeaders(ctx, item.URL, headers)
}

func (a *access) readPage(ctx context.Context, page *url.URL) (preview.Result, string, error) {
	return a.readPageWithHeaders(ctx, page, nil)
}

func (a *access) readPageWithHeaders(ctx context.Context, page *url.URL, headers http.Header) (preview.Result, string, error) {
	resp, err := safehttp.Get(ctx, a.client, page, headers)
	if err != nil {
		return preview.Result{}, "", err
	}
	defer resp.Body.Close()
	var buf bytes.Buffer
	if err := safehttp.Copy(&buf, resp.Body, maxPage); err != nil {
		return preview.Result{}, "", err
	}
	r, err := preview.Extract(buf.Bytes(), resp.Request.URL)
	return r, resp.Request.URL.Scheme + "://" + resp.Request.URL.Host + "/", err
}

func metadata(info Info, r preview.Result) Info {
	if info.Title == "" {
		info.Title = r.Title
	}
	if info.Author == "" {
		info.Author = r.Author
	}
	if info.Duration == 0 {
		info.Duration = r.Duration
	}
	return info
}

func (a *access) download(ctx context.Context, info Info, rawURL string, headers http.Header, dir string, limits Limits) (File, error) {
	file := File{Info: info}
	if info.Duration > limits.Duration {
		return file, ErrDuration
	}
	u, err := url.Parse(rawURL)
	if err != nil || rawURL == "" {
		return file, ErrUnavailable
	}
	resp, err := safehttp.Get(ctx, a.client, u, headers)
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
	file, err = verify(ctx, file, out.Name(), limits)
	return file, err
}

// resolve calls an operator-configured HTTPS service and keeps its credentials at that origin.
func (a *access) resolve(ctx context.Context, item link.Link, opts Options) (preview.Result, error) {
	u, err := url.Parse(opts.Endpoint)
	if err != nil || u.Scheme != "https" || safehttp.CheckURL(u) != nil {
		return preview.Result{}, ErrBackend
	}
	body, err := json.Marshal(map[string]string{"platform": item.Platform, "url": item.URL.String()})
	if err != nil {
		return preview.Result{}, ErrBackend
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return preview.Result{}, ErrBackend
	}
	req.Header.Set("Content-Type", "application/json")
	if opts.Token != "" {
		req.Header.Set("Authorization", "Bearer "+opts.Token)
	}
	client := *a.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return preview.Result{}, ErrBackend
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return preview.Result{}, ErrBackend
	}
	var buf bytes.Buffer
	if err := safehttp.Copy(&buf, resp.Body, 64<<10); err != nil {
		return preview.Result{}, ErrBackend
	}
	var result struct {
		Title    string `json:"title"`
		Author   string `json:"author"`
		MediaURL string `json:"video_url"`
		Seconds  int64  `json:"duration_seconds"`
	}
	if err := json.Unmarshal(buf.Bytes(), &result); err != nil || result.MediaURL == "" || result.Seconds < 0 || result.Seconds > 86400 {
		return preview.Result{}, ErrBackend
	}
	return preview.Result{Title: result.Title, Author: result.Author, MediaURL: result.MediaURL, Duration: time.Duration(result.Seconds) * time.Second}, nil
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
