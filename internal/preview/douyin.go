package preview

import (
	"bytes"
	"encoding/json"
	"math"
	"strings"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const douyinVideoRoute = "video_(id)/page"

type douyinItem struct {
	ID     string `json:"aweme_id"`
	Desc   string `json:"desc"`
	Author struct {
		Nickname string `json:"nickname"`
	} `json:"author"`
	Video struct {
		Duration int64 `json:"duration"`
		PlayAddr struct {
			URLs []string `json:"url_list"`
		} `json:"play_addr"`
	} `json:"video"`
}

// DouyinVideo extracts the watermarked source for the requested video from a
// public mobile share page. The caller supplies the ID from the share URL.
func DouyinVideo(body []byte, id string) (Result, error) {
	if len(body) > MaxDocumentBytes {
		return Result{}, ErrDocumentTooLarge
	}
	if id == "" || strings.Trim(id, "0123456789") != "" {
		return Result{}, ErrNoVideo
	}
	doc, err := html.Parse(bytes.NewReader(trimDocument(body)))
	if err != nil {
		return Result{}, err
	}
	var result Result
	var found bool
	for node := range doc.Descendants() {
		if node.Type != html.ElementNode || node.Namespace != "" || node.DataAtom != atom.Script ||
			attr(node, "src") != "" || insideTemplate(node) {
			continue
		}
		kind, _, _ := strings.Cut(strings.ToLower(attr(node, "type")), ";")
		switch strings.TrimSpace(kind) {
		case "", "text/javascript", "application/javascript":
			if item, ok := douyinRouterItem([]byte(nodeText(node)), id); ok {
				if found {
					return Result{}, ErrNoVideo
				}
				result, found = item.preview(), true
			}
		}
	}
	return result.finish()
}

func douyinRouterItem(script []byte, id string) (douyinItem, bool) {
	name, raw, ok := bytes.Cut(trimDocument(script), []byte("="))
	if !ok || strings.TrimSpace(string(name)) != "window._ROUTER_DATA" {
		return douyinItem{}, false
	}
	var router struct {
		LoaderData map[string]struct {
			ItemID    string `json:"itemId"`
			VideoInfo struct {
				Items []douyinItem `json:"item_list"`
			} `json:"videoInfoRes"`
		} `json:"loaderData"`
	}
	if err := json.Unmarshal(bytes.TrimSuffix(bytes.TrimSpace(raw), []byte(";")), &router); err != nil {
		return douyinItem{}, false
	}
	route := router.LoaderData[douyinVideoRoute]
	if route.ItemID != id {
		return douyinItem{}, false
	}
	var match douyinItem
	for _, item := range route.VideoInfo.Items {
		if item.ID != id {
			continue
		}
		if match.ID != "" {
			return douyinItem{}, false
		}
		match = item
	}
	return match, match.ID != ""
}

func (item douyinItem) preview() Result {
	result := Result{Title: strings.TrimSpace(item.Desc), Author: strings.TrimSpace(item.Author.Nickname)}
	if ms := item.Video.Duration; ms > 0 && ms <= int64(math.MaxInt64/time.Millisecond) {
		result.Duration = time.Duration(ms) * time.Millisecond
	}
	for _, raw := range item.Video.PlayAddr.URLs {
		source := absoluteMediaURL(raw, nil)
		if source != nil && source.Scheme == "https" && strings.EqualFold(source.Host, "aweme.snssdk.com") &&
			source.EscapedPath() == "/aweme/v1/playwm/" {
			result.MediaURL = source.String()
			break
		}
	}
	return result
}
