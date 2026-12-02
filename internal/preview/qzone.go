package preview

import (
	"bytes"
	"encoding/json"
	"math"
	"net/url"
	"regexp"
	"strings"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// The anonymous share page embeds a JSON result in a small JavaScript wrapper.
var qzoneDetailPrefix = regexp.MustCompile(`^(?:window\.shine0callback\s*=\s*(?:'[^'\r\n]{0,256}'|"[^"\r\n]{0,256}")\s*;\s*)?var\s+FrontPage\s*=\s*\{\s*loginUin\s*:\s*(?:'NaN'|"NaN"|'0'|"0"|''|"")\s*,\s*module\s*:\s*(?:"detail"|'detail')\s*,\s*data\s*:\s*`)
var qzoneVideoPath = regexp.MustCompile(`^/([0-9]{4}_[A-Za-z0-9]{8,80})\.f[0-9]{1,4}\.mp4$`)

const maxQzoneScriptBytes = 2 << 20

type qzonePost struct {
	Video   qzoneVideo `json:"cell_video"`
	Summary struct {
		Text string `json:"summary"`
	} `json:"cell_summary"`
	UserInfo struct {
		User struct {
			Nickname string `json:"nickname"`
		} `json:"user"`
	} `json:"cell_userinfo"`
	Pictures struct {
		Items []struct {
			Video qzoneVideo `json:"videodata"`
		} `json:"picdata"`
	} `json:"cell_pic"`
	Original *qzonePost `json:"cell_original"`
}

type qzoneVideo struct {
	ID           string `json:"videoid"`
	URL          string `json:"videourl"`
	ActionURL    string `json:"actionurl"`
	Description  string `json:"video_desc"`
	Type         int    `json:"videotype"`
	Status       int    `json:"videostatus"`
	Milliseconds int64  `json:"videotime"`
}

func isQzoneShare(page *url.URL) bool {
	if platformURL(page, "h5.qzone.qq.com") {
		return page.Path == "/ugc/share" || strings.HasPrefix(page.Path, "/ugc/share/")
	}
	return platformURL(page, "mobile.qzone.qq.com") && (page.Path == "/l" || strings.HasPrefix(page.Path, "/l/"))
}

func extractQzoneHTML(document *html.Node) Result {
	var result Result
	var found bool
	for node := range document.Descendants() {
		if node.Type != html.ElementNode || node.Namespace != "" || node.DataAtom != atom.Script ||
			attr(node, "src") != "" || insideTemplate(node) {
			continue
		}
		kind, _, _ := strings.Cut(strings.ToLower(attr(node, "type")), ";")
		switch strings.TrimSpace(kind) {
		case "", "text/javascript", "application/javascript":
			if item, ok := extractQzoneScript([]byte(nodeText(node))); ok {
				if found {
					return Result{}
				}
				result, found = item, true
			}
		}
	}
	return result
}

func extractQzoneScript(body []byte) (Result, bool) {
	if len(body) > maxQzoneScriptBytes {
		return Result{}, false
	}
	body = trimDocument(body)
	prefix := qzoneDetailPrefix.FindIndex(body)
	if prefix == nil || len(body) == prefix[1] || body[prefix[1]] != '{' {
		return Result{}, false
	}
	var envelope struct {
		Code *int       `json:"code"`
		Data *qzonePost `json:"data"`
	}
	decoder := json.NewDecoder(bytes.NewReader(body[prefix[1]:]))
	if err := decoder.Decode(&envelope); err != nil || envelope.Code == nil {
		return Result{}, false
	}
	// The JSON may be followed by other fields of FrontPage. Require a field
	// separator or the wrapper's closing brace after the strict JSON object.
	rest := bytes.TrimSpace(body[prefix[1]+int(decoder.InputOffset()):])
	if len(rest) == 0 || (rest[0] != ',' && rest[0] != '}') {
		return Result{}, false
	}
	if *envelope.Code != 0 || envelope.Data == nil {
		return Result{}, true
	}
	result := envelope.Data.preview()
	if result.MediaURL == "" && envelope.Data.Original != nil {
		if original := envelope.Data.Original.preview(); original.MediaURL != "" {
			original.fillMetadata(result)
			return original, true
		}
	}
	return result, true
}

func (p qzonePost) preview() Result {
	result := Result{Title: p.Summary.Text, Author: p.UserInfo.User.Nickname}
	if video := p.Video.preview(); video.MediaURL != "" {
		video.fillMetadata(result)
		return video
	}
	for _, item := range p.Pictures.Items {
		if video := item.Video.preview(); video.MediaURL != "" {
			video.fillMetadata(result)
			return video
		}
	}
	return result
}

func (v qzoneVideo) preview() Result {
	if v.Type != 2 || v.Status != 2 {
		return Result{}
	}
	for _, raw := range [...]string{v.URL, v.ActionURL} {
		candidate := absoluteMediaURL(raw, nil)
		if !platformURL(candidate, "photovideo.photo.qq.com", "vwecam.tc.qq.com") {
			continue
		}
		match := qzoneVideoPath.FindStringSubmatch(candidate.EscapedPath())
		if match == nil || match[1] != v.ID {
			continue
		}
		result := Result{Title: v.Description, MediaURL: candidate.String()}
		if v.Milliseconds > 0 && v.Milliseconds <= int64(math.MaxInt64/time.Millisecond) {
			result.Duration = time.Duration(v.Milliseconds) * time.Millisecond
		}
		return result
	}
	return Result{}
}
