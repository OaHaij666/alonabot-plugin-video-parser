package ytdlp

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/safehttp"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

type Metadata struct {
	Title    string         `json:"title"`
	Uploader string         `json:"uploader"`
	Channel  string         `json:"channel"`
	Seconds  json.Number    `json:"duration"`
	IsLive   bool           `json:"is_live"`
	Formats  []video.Format `json:"formats"`
}

const extractorTemplate = `{"title":%(title)j,"uploader":%(uploader)j,"channel":%(channel)j,"duration":%(duration)j,"is_live":%(is_live)j,"formats":%(formats.:.{url,protocol,ext,vcodec,acodec,http_headers,height,tbr,filesize,filesize_approx})j}`

func Extract(ctx context.Context, names, page, dir, operatorProxy, dnsOverHTTPS string) (Metadata, error) {
	var meta Metadata
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	proxy, err := safehttp.Proxy(ctx, operatorProxy, dnsOverHTTPS)
	if err != nil {
		return meta, video.ErrBackend
	}
	args := []string{
		"--ignore-config", "--no-plugin-dirs", "--no-remote-components", "--no-js-runtimes", "--no-cache-dir",
		"--no-playlist", "--playlist-items", "1", "--no-check-formats", "--no-progress", "--no-warnings", "--simulate",
		"--socket-timeout", "8", "--retries", "0", "--extractor-retries", "0", "--proxy", proxy,
		"--use-extractors", exactExtractorNames(names), "--output-na-placeholder", "null", "--print", extractorTemplate,
	}
	args = append(args, "--", page)
	if err := video.HelperJSON(ctx, dir, "yt-dlp", 1<<20, &meta, args...); err != nil {
		return meta, err
	}
	return meta, nil
}

func exactExtractorNames(extractors string) string {
	names := strings.Split(extractors, ",")
	for i, name := range names {
		names[i] = "^" + strings.ReplaceAll(name, ".", `\.`) + "$"
	}
	return strings.Join(names, ",")
}
