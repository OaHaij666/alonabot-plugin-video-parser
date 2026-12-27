// Package preview extracts video metadata from public HTML and JSON documents.
package preview

import (
	"bytes"
	"errors"
	"math"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ErrNoVideo means the document did not advertise a direct video source.
var ErrNoVideo = errors.New("no direct video source in preview")

// ErrDocumentTooLarge means the input exceeded MaxDocumentBytes.
var ErrDocumentTooLarge = errors.New("preview document too large")

// MaxDocumentBytes bounds the input size accepted by the extractors.
const MaxDocumentBytes = 8 << 20

const maxJSONDepth = 24

// Result contains metadata advertised by the document. Duration is zero when unknown.
// MediaURL is an unverified HTTP(S) candidate. The caller must validate its destination
// and each redirect before fetching it, then verify the response and enforce transfer limits.
// It can identify a manifest rather than a single video file.
type Result struct {
	Title    string
	Author   string
	MediaURL string
	Duration time.Duration
}

// Extract detects JSON or HTML and extracts the first suitable source. pageURL, if
// supplied, is the final document URL used to resolve relative media references.
// ErrNoVideo may be accompanied by usable metadata.
func Extract(body []byte, pageURL *url.URL) (Result, error) {
	if len(body) > MaxDocumentBytes {
		return Result{}, ErrDocumentTooLarge
	}
	body = trimDocument(body)
	if len(body) > 0 && (body[0] == '{' || body[0] == '[') {
		return ExtractJSON(body, pageURL)
	}
	return ExtractHTML(body, pageURL)
}

func trimDocument(body []byte) []byte {
	return bytes.TrimSpace(bytes.TrimPrefix(bytes.TrimSpace(body), []byte("\xef\xbb\xbf")))
}

func (r *Result) fillMetadata(fallback Result) {
	if r.Title == "" {
		r.Title = fallback.Title
	}
	if r.Author == "" {
		r.Author = fallback.Author
	}
	if r.Duration == 0 {
		r.Duration = fallback.Duration
	}
}

func (r Result) finish() (Result, error) {
	if r.MediaURL == "" {
		return r, ErrNoVideo
	}
	return r, nil
}

func absoluteMediaURL(raw string, pageURL *url.URL) *url.URL {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.HasPrefix(raw, "#") || strings.ContainsAny(raw, "\\\r\n\t") {
		return nil
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Opaque != "" {
		return nil
	}
	if pageURL != nil {
		parsed = pageURL.ResolveReference(parsed)
	}
	if (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Hostname() == "" || parsed.User != nil {
		return nil
	}
	parsed.Fragment = ""
	parsed.RawFragment = ""
	if pageURL != nil && parsed.Scheme == pageURL.Scheme && parsed.Host == pageURL.Host && parsed.EscapedPath() == pageURL.EscapedPath() && parsed.RawQuery == pageURL.RawQuery {
		return nil
	}
	return parsed
}

// mediaURL distinguishes explicitly declared media from Open Graph player URLs and
// ambiguous plural media records, which need a known MIME type or video extension.
func mediaURL(raw, mime string, pageURL *url.URL, explicit bool) string {
	parsed := absoluteMediaURL(raw, pageURL)
	if parsed == nil {
		return ""
	}
	mime, _, _ = strings.Cut(strings.ToLower(strings.TrimSpace(mime)), ";")
	mime = strings.TrimSpace(mime)
	switch path.Ext(strings.ToLower(parsed.Path)) {
	case ".htm", ".html", ".xhtml", ".swf", ".png", ".jpg", ".jpeg", ".webp", ".avif", ".gif", ".svg", ".mp3", ".m4a", ".aac", ".wav", ".vtt", ".srt":
		return ""
	}
	if mime != "" && mime != "application/octet-stream" {
		if strings.HasPrefix(mime, "video/") || mime == "application/vnd.apple.mpegurl" || mime == "application/x-mpegurl" || mime == "application/dash+xml" {
			return parsed.String()
		}
		return ""
	}
	if explicit {
		return parsed.String()
	}
	switch path.Ext(strings.ToLower(parsed.Path)) {
	case ".mp4", ".m4v", ".webm", ".mov", ".mkv", ".flv", ".ogv", ".3gp", ".m3u8", ".mpd":
		return parsed.String()
	default:
		return ""
	}
}

var isoDuration = regexp.MustCompile(`^P(?:(\d+(?:\.\d+)?)D)?(?:T(?:(\d+(?:\.\d+)?)H)?(?:(\d+(?:\.\d+)?)M)?(?:(\d+(?:\.\d+)?)S)?)?$`)

func parseDuration(value string) time.Duration {
	value = strings.TrimSpace(value)
	if seconds, err := strconv.ParseFloat(value, 64); err == nil {
		return durationSeconds(seconds)
	}
	matches := isoDuration.FindStringSubmatch(value)
	if matches == nil || strings.HasSuffix(value, "T") {
		return 0
	}
	var seconds float64
	for i, units := range [...]float64{86400, 3600, 60, 1} {
		if n, err := strconv.ParseFloat(matches[i+1], 64); err == nil {
			seconds += n * units
		} else if matches[i+1] != "" {
			return 0
		}
	}
	return durationSeconds(seconds)
}

func durationSeconds(seconds float64) time.Duration {
	nanoseconds := seconds * float64(time.Second)
	if !(nanoseconds > 0 && nanoseconds < float64(math.MaxInt64)) {
		return 0
	}
	return time.Duration(nanoseconds)
}
