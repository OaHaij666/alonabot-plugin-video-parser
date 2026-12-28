package bilibili

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

const (
	passportHost = "passport.bilibili.com"
	qrScanHost   = "account.bilibili.com"
	qrScanPath   = "/h5/account-h5/auth/scan-web"
	qrCreatePath = "/x/passport-login/web/qrcode/generate"
	qrPollPath   = "/x/passport-login/web/qrcode/poll"
	qrPending    = 86101
	qrScanned    = 86090
	qrExpired    = 86038
	qrInterval   = 2 * time.Second
)

// ErrQRExpired 表示 B 站已关闭本次挑战，不应继续轮询。
var ErrQRExpired = errors.New("bilibili: qr challenge expired")

// QRLogin 绑定 B 站签发的一次性扫码挑战和最初的网络出口。
// URL 只能发给发起本次登录的管理员。
type QRLogin struct {
	URL    string
	key    string
	client *http.Client
}

// BeginQR 使用平台自身的网页登录入口发起挑战，不读取本机浏览器会话。
// 调用方管理客户端及后续等待的超时。
func BeginQR(ctx context.Context, client *http.Client) (*QRLogin, error) {
	passport := fixedOriginClient(client)
	var data struct {
		URL string `json:"url"`
		Key string `json:"qrcode_key"`
	}
	if _, err := apiGet(ctx, passport, passportHost, qrCreatePath, nil, passportHeaders(), &data); err != nil {
		return nil, err
	}
	u, err := url.Parse(data.URL)
	if err != nil || u.Scheme != "https" || u.Host != qrScanHost || u.Path != qrScanPath || u.User != nil || u.Fragment != "" || data.Key == "" || len(data.Key) > 128 {
		return nil, errors.New("bilibili: invalid qr challenge")
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil || len(q["qrcode_key"]) != 1 || q.Get("qrcode_key") != data.Key {
		return nil, errors.New("bilibili: mismatched qr challenge")
	}
	return &QRLogin{URL: data.URL, key: data.Key, client: passport}, nil
}

// Wait 在管理员用 B 站客户端确认后返回会话值，或在取消、失败、过期时结束。
// 不自动重启挑战，不保留其他 Cookie 或刷新令牌。
func (q *QRLogin) Wait(ctx context.Context) (string, error) {
	tick := time.NewTicker(qrInterval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-tick.C:
			value, err := q.poll(ctx)
			if value != "" || err != nil {
				return value, err
			}
		}
	}
}

// poll 只接受成功响应中签发的 SESSDATA。未扫码或待确认时返回空值。
func (q *QRLogin) poll(ctx context.Context) (string, error) {
	var data struct {
		Code *int `json:"code"`
	}
	headers, err := apiGet(ctx, q.client, passportHost, qrPollPath, url.Values{"qrcode_key": {q.key}}, passportHeaders(), &data)
	if err != nil {
		return "", err
	}
	if data.Code == nil {
		return "", errors.New("bilibili: missing qr status")
	}
	switch *data.Code {
	case qrPending, qrScanned:
		return "", nil
	case qrExpired:
		return "", ErrQRExpired
	case 0:
		for _, cookie := range (&http.Response{Header: headers}).Cookies() {
			if cookie.Name == sessionCookie && cookie.MaxAge >= 0 {
				value, err := sessionValue(cookie.Value)
				if err == nil && value != "" {
					return value, nil
				}
			}
		}
		return "", errors.New("bilibili: confirmed qr login did not issue a session cookie")
	default:
		return "", fmt.Errorf("bilibili: unknown qr status %d", *data.Code)
	}
}

func passportHeaders() http.Header {
	return http.Header{"Referer": {referer}}
}
