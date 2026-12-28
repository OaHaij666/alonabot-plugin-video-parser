package bilibili

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestQRStates(t *testing.T) {
	const create = `{"code":0,"data":{"url":"https://account.bilibili.com/h5/account-h5/auth/scan-web?qrcode_key=fictional","qrcode_key":"fictional"}}`
	responses := []string{
		`{"code":0,"data":{"code":86101}}`, // 等扫码
		`{"code":0,"data":{"code":86090}}`, // 等确认
		`{"code":0,"data":{"code":86038}}`,
		`{"code":0,"data":{}}`,
		`{"code":0,"data":{"code":0}}`,
	}
	steps := 0
	client := &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != passportHost || req.URL.Scheme != "https" || req.Header.Get("Cookie") != "" {
			t.Fatal("扫码请求的目标或请求头异常")
		}
		headers := http.Header{"Set-Cookie": {"SESSDATA=sample%2Cvalue; Secure; HttpOnly", "other=discard"}}
		if steps == 0 {
			steps++
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(create)), Header: headers}, nil
		}
		if req.URL.Path != qrPollPath || req.URL.Query().Get("qrcode_key") != "fictional" {
			t.Fatal("轮询不是为本次挑战发起的")
		}
		body := responses[steps-1]
		steps++
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: headers}, nil
	})}
	qr, err := BeginQR(t.Context(), client)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		if s, err := qr.poll(t.Context()); s != "" || err != nil {
			t.Fatalf("尚未确认时返回了会话或错误，阶段 %d: %v", i, err)
		}
	}
	if s, err := qr.poll(t.Context()); s != "" || !errors.Is(err, ErrQRExpired) {
		t.Fatal("未区分二维码过期")
	}
	if s, err := qr.poll(t.Context()); s != "" || err == nil {
		t.Fatal("缺少状态码时误判为登录成功")
	}
	if s, err := qr.poll(t.Context()); s != "sample%2Cvalue" || err != nil {
		t.Fatal("确认后未读取 B 站签发的 SESSDATA")
	}
}

func TestQRChallengeMustBeFirstParty(t *testing.T) {
	for _, scan := range []string{
		"https://www.example.com/h5/account-h5/auth/scan-web?qrcode_key=fictional",
		"https://account.bilibili.com/h5/account-h5/auth/scan-web?qrcode_key=fictional&qrcode_key=other",
		"https://account.bilibili.com/h5/account-h5/auth/scan-web?qrcode_key=other",
	} {
		client := &http.Client{Transport: transport(func(*http.Request) (*http.Response, error) {
			body := `{"code":0,"data":{"url":"` + scan + `","qrcode_key":"fictional"}}`
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
		})}
		if qr, err := BeginQR(t.Context(), client); qr != nil || err == nil || strings.Contains(err.Error(), "fictional") {
			t.Fatal("挑战地址校验不足或回显了挑战 key")
		}
	}
}
