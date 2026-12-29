package heybox

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/bytelimit"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/network"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

// guestAPIBase 为公开客户端使用的帖子接口地址。
const guestAPIBase = "https://api.xiaoheihe.cn"

// guestClientKey 为公开客户端随安装包分发的游客签名参数，仅用于公开帖子接口。
const guestClientKey = "LFEJGJJOKCEHODNMNFIKKONFBKIHJFKB"

const (
	guestClientVersion = "1.3.396"
	guestID            = "-1"
	maxAPIBytes        = 4 << 20
)

// errNoVideo 表示接口确认公开帖子没有可提取的视频。
var errNoVideo = errors.New("post has no video")

// errCaptcha 表示接口要求完成风控验证，本次不再尝试其他取件方式。
var errCaptcha = errors.New("verification required")

// guestQuery 按公开客户端的游客请求构造签名参数。device 为 16 位十六进制设备标识。
func guestQuery(path, postID, device, nonce string, timestamp int64) url.Values {
	mac := hmac.New(sha512.New, []byte(guestClientKey))
	mac.Write([]byte(strings.TrimRight(path, "/") + "/" + strconv.FormatInt(timestamp, 10) + device + guestID))
	checksum := ^uint32(0)
	for _, raw := range mac.Sum(nil) {
		checksum ^= uint32(raw)
		for range 8 {
			if checksum&1 == 1 {
				checksum = checksum>>1 ^ 0x88A4B5A0
			} else {
				checksum >>= 1
			}
		}
	}
	return url.Values{
		"link_id":   {postID},
		"version":   {guestClientVersion},
		"imei":      {device},
		"nonce":     {nonce},
		"hkey":      {fmt.Sprintf("%08X", ^checksum)},
		"os_type":   {"Android"},
		"x_os_type": {"Android"},
		"_time":     {strconv.FormatInt(timestamp, 10)},
		"x_app":     {"heybox"},
	}
}

// guestClient 保存本次请求的公开接口访问条件，模拟普通游客客户端。
type guestClient struct {
	ctx    context.Context
	client *http.Client
	now    func() time.Time
}

func (c guestClient) randomHex(length int) string {
	raw := make([]byte, length)
	if _, err := rand.Read(raw); err != nil {
		return ""
	}
	return hex.EncodeToString(raw)
}

// nonce 生成公开客户端同款长度的请求随机串。
func (c guestClient) nonce() string {
	const alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return ""
	}
	for i, value := range raw {
		raw[i] = alphabet[int(value)%len(alphabet)]
	}
	return string(raw)
}

// apiHeaders 为固定 API 域名提供公开客户端同款请求头。
func apiHeaders() http.Header {
	return http.Header{
		"Accept":     {"application/json, text/plain, */*"},
		"Referer":    {"https://www.xiaoheihe.cn/"},
		"Origin":     {"https://www.xiaoheihe.cn"},
		"User-Agent": {"Mozilla/5.0 (Windows NT 10.0; WOW64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/55.0.2883.87 UBrowser/6.2.4098.3 Safari/537.36"},
	}
}

// getJSON 请求固定 API 并限制响应大小。
func (c guestClient) getJSON(path string, query url.Values) ([]byte, error) {
	endpoint, err := url.Parse(guestAPIBase + path)
	if err != nil {
		return nil, video.ErrUnavailable
	}
	endpoint.RawQuery = query.Encode()
	resp, err := network.Get(c.ctx, c.client, endpoint, apiHeaders())
	if err != nil {
		slog.DebugContext(c.ctx, "heybox 游客接口请求失败", "path", path, "reason", err)
		return nil, err
	}
	defer resp.Body.Close()
	var buf bytes.Buffer
	if err := bytelimit.Copy(&buf, resp.Body, maxAPIBytes); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

type guestLink struct {
	Status string `json:"status"`
	Msg    string `json:"msg"`
	Result struct {
		Link struct {
			Title    string      `json:"title"`
			Linkid   json.Number `json:"linkid"`
			HasVideo int         `json:"has_video"`
			VideoURL string      `json:"video_url"`
		} `json:"link"`
	} `json:"result"`
}

type guestVideo struct {
	Status   string `json:"status"`
	Msg      string `json:"msg"`
	VideoURL string `json:"video_url"`
}

// fetchGuestVideo 按游客流程查询公开帖子，返回正文视频地址和帖子标题。
// 帖子没有视频时返回 errNoVideo，接口要求验证时返回 errCaptcha，
// 其余失败交给调用方决定是否回退到公开页面。
func fetchGuestVideo(a guestClient, postID string) (string, string, error) {
	// 服务端会随机拒绝部分游客请求，换新签名再试一次。
	for attempt := range 2 {
		device := a.randomHex(8)
		nonce := a.nonce()
		now := a.now()
		view := guestQuery("/bbs/app/link/web/view", postID, device, nonce, now.Unix())
		view.Set("return_json", "1")
		body, err := a.getJSON("/bbs/app/link/web/view", view)
		if err != nil {
			return "", "", err
		}
		var link guestLink
		if err := json.Unmarshal(body, &link); err != nil {
			slog.DebugContext(a.ctx, "heybox 帖子响应无法解析", "bytes", len(body))
			return "", "", err
		}
		switch link.Status {
		case "ok":
			return readGuestLink(a, link, device)
		case "show_captcha":
			// 风控验证只能由用户在客户端完成，插件不重试。
			return "", "", errCaptcha
		default:
			slog.DebugContext(a.ctx, "heybox 帖子响应状态", "status", link.Status, "msg", link.Msg)
			if attempt == 0 {
				continue
			}
			return "", "", fmt.Errorf("heybox view status %q", link.Status)
		}
	}
	return "", "", video.ErrUnavailable
}

// readGuestLink 读取已确认存在的帖子，必要时查询视频详情接口。
func readGuestLink(a guestClient, link guestLink, device string) (string, string, error) {
	post := link.Result.Link
	title := strings.TrimSpace(post.Title)
	if post.HasVideo == 0 {
		return "", title, errNoVideo
	}
	if post.VideoURL != "" {
		return post.VideoURL, title, nil
	}
	videoPath := "/bbs/app/api/video/info"
	info := guestQuery(videoPath, post.Linkid.String(), device, a.nonce(), a.now().Unix())
	info.Set("x_client_type", "mobile")
	body, err := a.getJSON(videoPath, info)
	if err != nil {
		return "", title, err
	}
	var media guestVideo
	if err := json.Unmarshal(body, &media); err != nil {
		return "", title, err
	}
	if media.Status == "show_captcha" {
		return "", title, errCaptcha
	}
	if media.Status != "ok" {
		return "", title, fmt.Errorf("heybox video status %q", media.Status)
	}
	if media.VideoURL == "" {
		return "", title, errNoVideo
	}
	return media.VideoURL, title, nil
}
