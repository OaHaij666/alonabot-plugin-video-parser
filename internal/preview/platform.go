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

// ZhihuVideoAPI 返回知乎独立视频页对应的接口地址，其他链接返回 nil。
// 接口响应可交给 [ExtractJSON] 解析。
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
	// 优先选用标清视频，减少聊天场景下的下载量。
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

// TikTokServiceNotice 只识别官方香港停服页，普通介绍页、验证页或无视频页面不推断为地区限制。
func TikTokServiceNotice(page *url.URL, body []byte) bool {
	if !platformURL(page, "www.tiktok.com", "tiktok.com") || strings.TrimSuffix(page.Path, "/") != "/hk/about" {
		return false
	}
	text := bytes.ToLower(body)
	return bytes.Contains(text, []byte("hong kong")) && bytes.Contains(text, []byte("discontinued"))
}
