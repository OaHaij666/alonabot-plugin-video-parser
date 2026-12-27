package preview

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
)

type object = map[string]any

// ExtractJSON accepts schema.org VideoObject data or an explicitly shaped
// video record. Common document envelopes such as data and props.pageProps
// may wrap the record. Arbitrary URL strings and player embeds are ignored.
func ExtractJSON(body []byte, pageURL *url.URL) (Result, error) {
	if len(body) > MaxDocumentBytes {
		return Result{}, ErrDocumentTooLarge
	}
	root, err := decodeJSON(trimDocument(body))
	if err != nil {
		return Result{}, fmt.Errorf("decode preview JSON: %w", err)
	}
	if isZhihuVideoAPI(pageURL) {
		return extractZhihuVideo(root, pageURL).finish()
	}
	structured := jsonVideo(root, pageURL, 0, false, true)
	if structured.MediaURL != "" {
		return structured, nil
	}
	result := jsonVideo(root, pageURL, 0, false, false)
	result.fillMetadata(structured)
	return result.finish()
}

func decodeJSON(body []byte) (any, error) {
	var root any
	err := json.Unmarshal(body, &root)
	return root, err
}

// Only descend through recognized document and media fields. Besides bounding
// recursion, this avoids treating unrelated preloads and image URLs as videos.
func jsonVideo(value any, pageURL *url.URL, depth int, inVideo, linkedData bool) Result {
	if depth > maxJSONDepth {
		return Result{}
	}
	var fallback Result
	switch value := value.(type) {
	case []any:
		for _, item := range value {
			result := jsonVideo(item, pageURL, depth+1, inVideo, linkedData)
			if result.MediaURL != "" {
				return result
			}
			fallback.fillMetadata(result)
		}
	case object:
		mime := pickString(value, "encodingFormat", "mimeType", "mime_type", "contentType", "type")
		typed := isVideoObject(value["@type"])
		var metadata Result
		if typed {
			metadata = objectMetadata(value)
			metadata.MediaURL = mediaURL(stringsFrom(value["contentUrl"]), mime, pageURL, true)
		} else if !linkedData {
			metadata = objectMetadata(value)
			metadata.MediaURL = recordSource(value, mime, inVideo, pageURL)
		}
		if metadata.MediaURL != "" {
			return metadata
		}
		fallback = metadata
		keys := []string{"mainEntity", "video", "@graph", "subjectOf", "hasPart"}
		if !linkedData {
			keys = append(keys, "videoInfo", "video_info", "videos", "media", "attachments", "data", "result", "item", "post", "note", "props", "pageProps")
		}
		for _, key := range keys {
			child := jsonVideo(value[key], pageURL, depth+1, !linkedData && isVideoField(key), linkedData)
			if child.MediaURL != "" {
				child.fillMetadata(metadata)
				return child
			}
			fallback.fillMetadata(child)
		}
	}
	return fallback
}

func isVideoField(key string) bool {
	return key == "video" || key == "videos" || key == "videoInfo" || key == "video_info"
}

func recordSource(value object, mime string, inVideo bool, pageURL *url.URL) string {
	kind := pickString(value, "media_type", "mediaType", "type")
	videoKind := strings.EqualFold(kind, "video") || strings.HasPrefix(strings.ToLower(kind), "video/")
	if kind != "" && strings.EqualFold(kind, mime) && !strings.Contains(mime, "/") {
		mime = ""
	}
	fields := []string{"video_url", "videoUrl", "play_url", "playUrl"}
	if inVideo || videoKind {
		fields = append(fields, "contentUrl", "url", "src")
	}
	for _, key := range fields {
		if result := mediaURL(stringsFrom(value[key]), mime, pageURL, true); result != "" {
			return result
		}
	}
	if inVideo || videoKind {
		if result := sourcesFrom(value["sources"], pageURL); result != "" {
			return result
		}
	}
	return ""
}

func sourcesFrom(value any, pageURL *url.URL) string {
	sources, _ := value.([]any)
	for _, source := range sources {
		switch source := source.(type) {
		case string:
			if result := mediaURL(source, "", pageURL, false); result != "" {
				return result
			}
		case object:
			mime := pickString(source, "mimeType", "mime_type", "type")
			for _, key := range [...]string{"src", "url"} {
				if result := mediaURL(stringsFrom(source[key]), mime, pageURL, false); result != "" {
					return result
				}
			}
		}
	}
	return ""
}

func isVideoObject(value any) bool {
	switch value := value.(type) {
	case string:
		return slices.Contains([]string{"VideoObject", "schema:VideoObject", "https://schema.org/VideoObject", "http://schema.org/VideoObject"}, value)
	case []any:
		for _, item := range value {
			if kind, ok := item.(string); ok && isVideoObject(kind) {
				return true
			}
		}
	}
	return false
}

func objectMetadata(value object) Result {
	result := Result{Title: pickString(value, "title", "name", "headline")}
	for _, key := range [...]string{"author", "creator", "uploader"} {
		switch author := value[key].(type) {
		case string:
			result.Author = strings.TrimSpace(author)
		case object:
			result.Author = pickString(author, "name", "nickname", "displayName", "username")
		case []any:
			for _, item := range author {
				if record, ok := item.(object); ok {
					result.Author = pickString(record, "name", "nickname", "displayName", "username")
					if result.Author != "" {
						break
					}
				}
			}
		}
		if result.Author != "" {
			break
		}
	}
	for _, key := range [...]string{"duration", "durationSeconds", "duration_seconds"} {
		switch duration := value[key].(type) {
		case string:
			result.Duration = parseDuration(duration)
		case float64:
			result.Duration = durationSeconds(duration)
		}
		if result.Duration != 0 {
			break
		}
	}
	return result
}

func pickString(record object, keys ...string) string {
	for _, key := range keys {
		if value := stringsFrom(record[key]); value != "" {
			return value
		}
	}
	return ""
}

func stringsFrom(value any) string {
	text, _ := value.(string)
	return strings.TrimSpace(text)
}

// assignedJSON decodes strict JSON at a recognized script assignment. The
// script is never evaluated. A trailing semicolon is the only extra syntax.
func assignedJSON(body []byte) (any, bool) {
	name, data, ok := bytes.Cut(trimDocument(body), []byte("="))
	if !ok {
		return nil, false
	}
	switch strings.TrimSpace(string(name)) {
	case "window.__INITIAL_STATE__", "window.__INITIAL_DATA__", "window.__PRELOADED_STATE__":
	default:
		return nil, false
	}
	root, err := decodeJSON(bytes.TrimSpace(bytes.TrimSuffix(bytes.TrimSpace(data), []byte(";"))))
	return root, err == nil
}
