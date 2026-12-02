package video

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/safehttp"
)

// bilibiliProgressive uses the public HTML5 player endpoint when the preferred
// streams are unavailable or hosted on unsupported CDN ports.
func (a *access) bilibiliProgressive(ctx context.Context, file File, canonicalURL, dir string, limits Limits) (File, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	page, err := url.Parse(canonicalURL)
	if err != nil || page.Hostname() != "www.bilibili.com" || !strings.HasPrefix(page.Path, "/video/") {
		return file, ErrUnavailable
	}
	id := strings.Trim(page.Path[len("/video/"):], "/")
	if len(id) < 3 {
		return file, ErrUnavailable
	}
	identity := url.Values{}
	switch strings.ToLower(id[:2]) {
	case "bv":
		identity.Set("bvid", "BV"+id[2:])
	case "av":
		identity.Set("aid", id[2:])
	default:
		return file, ErrUnavailable
	}
	var view struct {
		Title string `json:"title"`
		Owner struct {
			Name string `json:"name"`
		} `json:"owner"`
		Pages []struct {
			CID      int64 `json:"cid"`
			Page     int   `json:"page"`
			Duration int64 `json:"duration"`
		} `json:"pages"`
	}
	if err := a.biliJSON(ctx, "/x/web-interface/view", identity, &view); err != nil {
		return file, err
	}
	pageNumber, err := strconv.Atoi(page.Query().Get("p"))
	if err != nil || pageNumber < 1 {
		return file, ErrUnavailable
	}
	var cid int64
	for _, part := range view.Pages {
		if part.Page == pageNumber {
			cid = part.CID
			if part.Duration > int64(limits.Duration/time.Second) {
				return file, ErrDuration
			}
			break
		}
	}
	if cid <= 0 {
		return file, ErrUnavailable
	}
	if file.Info.Title == "" {
		file.Info.Title = cleanMetadata(view.Title)
	}
	if file.Info.Author == "" {
		file.Info.Author = cleanMetadata(view.Owner.Name)
	}
	identity.Set("cid", strconv.FormatInt(cid, 10))
	identity.Set("fnval", "1")
	identity.Set("platform", "html5")
	var lastErr error
	for _, quality := range []string{"64", "16"} {
		identity.Set("qn", quality)
		var play struct {
			Streams []struct {
				URL  string `json:"url"`
				Size int64  `json:"size"`
			} `json:"durl"`
		}
		if err := a.biliJSON(ctx, "/x/player/playurl", identity, &play); err != nil || len(play.Streams) != 1 {
			continue
		}
		stream := play.Streams[0]
		if stream.Size > limits.Bytes {
			lastErr = safehttp.ErrTooLarge
			continue
		}
		candidate, err := a.download(ctx, file.Info, stream.URL, bilibiliHeaders(), dir, limits)
		if err == nil || errors.Is(err, ErrDuration) || errors.Is(err, ErrHelper) {
			return candidate, err
		}
		if lastErr == nil || !errors.Is(lastErr, safehttp.ErrTooLarge) {
			lastErr = err
		}
	}
	if lastErr != nil {
		return file, lastErr
	}
	return file, ErrUnavailable
}

func bilibiliHeaders() http.Header { return http.Header{"Referer": {"https://www.bilibili.com/"}} }

func (a *access) biliJSON(ctx context.Context, path string, values url.Values, value any) error {
	u := &url.URL{Scheme: "https", Host: "api.bilibili.com", Path: path, RawQuery: values.Encode()}
	resp, err := safehttp.Get(ctx, a.client, u, bilibiliHeaders())
	if err != nil {
		return ErrUnavailable
	}
	defer resp.Body.Close()
	var data bytes.Buffer
	if err := safehttp.Copy(&data, resp.Body, 512<<10); err != nil {
		return ErrUnavailable
	}
	var result struct {
		Code *int            `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(data.Bytes(), &result); err != nil || result.Code == nil || *result.Code != 0 || json.Unmarshal(result.Data, value) != nil {
		return ErrUnavailable
	}
	return nil
}
