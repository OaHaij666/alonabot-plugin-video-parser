package preview

import (
	"bytes"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

var zhihuVideoPath = regexp.MustCompile(`^/zvideo/([0-9]{1,24})/?$`)
var zhihuAPIPath = regexp.MustCompile(`^/api/v4/zvideos/[0-9]{1,24}$`)

// ZhihuVideoAPI returns the same-platform JSON endpoint for a standalone video
// link, or nil for other URLs. The response can be passed to ExtractJSON.
func ZhihuVideoAPI(pageURL *url.URL) *url.URL {
	if !platformURL(pageURL, "zhihu.com", "www.zhihu.com") {
		return nil
	}
	match := zhihuVideoPath.FindStringSubmatch(pageURL.EscapedPath())
	if match == nil {
		return nil
	}
	return &url.URL{Scheme: "https", Host: "www.zhihu.com", Path: "/api/v4/zvideos/" + match[1]}
}

func isZhihuVideoAPI(pageURL *url.URL) bool {
	return platformURL(pageURL, "www.zhihu.com") && zhihuAPIPath.MatchString(pageURL.EscapedPath())
}

func extractZhihuVideo(value any, pageURL *url.URL) Result {
	root, _ := value.(object)
	result := objectMetadata(root)
	video, _ := root["video"].(object)
	if stringsFrom(root["type"]) != "zvideo" || explicitlyFalse(root["is_visible"]) ||
		video["is_paid"] == true || video["is_trial"] == true || stringsFrom(video["status"]) != "success" {
		return result
	}
	result.fillMetadata(objectMetadata(video))
	playlist, _ := video["playlist"].(object)
	// Start with standard definition to bound download effort in chat.
	for _, format := range [...]string{"sd", "ld", "hd", "fhd"} {
		entry, _ := playlist[format].(object)
		for _, key := range [...]string{"url", "play_url"} {
			if candidate := mediaURL(stringsFrom(entry[key]), "", pageURL, true); candidate != "" {
				result.MediaURL = candidate
				return result
			}
		}
	}
	return result
}

func extractKuaishouScript(body []byte, pageURL *url.URL) Result {
	if !platformURL(pageURL, "v.m.chenzhongtech.com", "v.m.kuaishou.com", "www.kuaishou.com", "m.kuaishou.com", "m.gifshow.com") {
		return Result{}
	}
	name, raw, ok := bytes.Cut(trimDocument(body), []byte("="))
	if !ok || strings.TrimSpace(string(name)) != "window.INIT_STATE" {
		return Result{}
	}
	payload, err := decodeJSON(bytes.TrimSuffix(bytes.TrimSpace(raw), []byte(";")))
	if err != nil {
		return Result{}
	}
	root, _ := payload.(object)
	var selected Result
	for _, record := range root {
		entry, _ := record.(object)
		photo, _ := entry["photo"].(object)
		if photo["photoType"] != "VIDEO" || photo["singlePicture"] == true {
			continue
		}
		result := Result{Title: stringsFrom(photo["caption"]), Author: stringsFrom(photo["userName"])}
		if milliseconds, ok := photo["duration"].(float64); ok {
			result.Duration = durationSeconds(milliseconds / 1000)
		}
		entries, _ := photo["mainMvUrls"].([]any)
		for _, entry := range entries {
			variant, _ := entry.(object)
			candidate := absoluteMediaURL(stringsFrom(variant["url"]), pageURL)
			if candidate == nil || !koVideoCDN(candidate) {
				continue
			}
			result.MediaURL = mediaURL(candidate.String(), "", pageURL, true)
			if result.MediaURL != "" {
				if selected.MediaURL != "" {
					return Result{}
				}
				selected = result
				break
			}
		}
	}
	return selected
}

func koVideoCDN(candidate *url.URL) bool {
	host := strings.ToLower(candidate.Hostname())
	return candidate.Scheme == "https" && (host == "kwimgs.com" || strings.HasSuffix(host, ".kwimgs.com"))
}

func platformURL(candidate *url.URL, hosts ...string) bool {
	return candidate != nil && candidate.Scheme == "https" && candidate.Opaque == "" &&
		candidate.User == nil && candidate.Port() == "" && slices.Contains(hosts, strings.ToLower(candidate.Hostname()))
}

func explicitlyFalse(value any) bool {
	flag, ok := value.(bool)
	return ok && !flag
}
