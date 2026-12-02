package preview

import (
	"errors"
	"strings"
	"testing"
	"time"
)

const qzoneTestPageURL = "https://h5.qzone.qq.com/ugc/share/abc?appid=311&ciphertext=abc"
const qzoneTestVideo = `{"videoid":"1074_exampleVideo1","videourl":"https://photovideo.photo.qq.com/1074_exampleVideo1.f0.mp4?dis_k=opaque&dis_t=10","actionurl":"","videotype":2,"videostatus":2,"videotime":57208}`
const qzoneTestSummary = `"cell_summary":{"summary":"A short walk"},"cell_userinfo":{"user":{"nickname":"Example user"}}`

func qzonePage(body string) string {
	return qzoneEnvelope(`{"code":0,"data":` + body + `}`)
}

func qzoneEnvelope(envelope string) string {
	return `<script type="application/javascript">window.shine0callback = '';var FrontPage = {loginUin : 'NaN',module : "detail",data   : ` + envelope +
		`,times : {},isPublic : false,isOriginPublic : false};</script>`
}

func TestExtractQzoneShare(t *testing.T) {
	page := parseURL(t, qzoneTestPageURL)
	want := Result{
		Title: "A short walk", Author: "Example user", Duration: 57208 * time.Millisecond,
		MediaURL: "https://photovideo.photo.qq.com/1074_exampleVideo1.f0.mp4?dis_k=opaque&dis_t=10",
	}
	for name, body := range map[string]string{
		"video post":  `{"cell_video":` + qzoneTestVideo + `,` + qzoneTestSummary + `}`,
		"photo album": `{"cell_pic":{"picdata":[{"videodata":{}},{"videodata":` + qzoneTestVideo + `}]},` + qzoneTestSummary + `}`,
		"repost":      `{"cell_original":{"cell_video":` + qzoneTestVideo + `,` + qzoneTestSummary + `}}`,
	} {
		t.Run(name, func(t *testing.T) {
			if got, err := ExtractHTML([]byte(qzonePage(body)), page); err != nil || got != want {
				t.Fatalf("ExtractHTML() = %+v, %v, want %+v", got, err, want)
			}
		})
	}
}

func TestExtractQzoneLegacyCDN(t *testing.T) {
	page := parseURL(t, qzoneTestPageURL)
	media := "https://vwecam.tc.qq.com/1006_legacyVideo1.f20.mp4?ptype=http&vkey=opaque"
	video := `{"videoid":"1006_legacyVideo1","videourl":"","actionurl":"` + media + `","videotype":2,"videostatus":2,"videotime":20995}`
	got, err := ExtractHTML([]byte(qzonePage(`{"cell_video":`+video+`}`)), page)
	if err != nil || got.MediaURL != media || got.Duration != 20995*time.Millisecond {
		t.Fatalf("ExtractHTML() = %+v, %v", got, err)
	}
}

func TestExtractQzoneRejectsUntrustedVideo(t *testing.T) {
	page := parseURL(t, qzoneTestPageURL)
	fixture := qzonePage(`{"cell_video":` + qzoneTestVideo + `}`)
	for name, body := range map[string]string{
		"nonzero code":  strings.Replace(fixture, `"code":0`, `"code":-4403`, 1),
		"missing code":  strings.Replace(fixture, `"code":0,`, "", 1),
		"wrong type":    strings.Replace(fixture, `"videotype":2`, `"videotype":0`, 1),
		"nonplayable":   strings.Replace(fixture, `"videostatus":2`, `"videostatus":6`, 1),
		"logged in":     strings.Replace(fixture, `loginUin : 'NaN'`, `loginUin : '1234'`, 1),
		"wrong id":      strings.Replace(fixture, `"1074_exampleVideo1"`, `"1074_otherVideoID"`, 1),
		"foreign host":  strings.Replace(fixture, `photovideo.photo.qq.com`, `photovideo.photo.qq.com.example.org`, 1),
		"insecure URL":  strings.Replace(fixture, `https://`, `http://`, 1),
		"non-MP4":       strings.Replace(fixture, `.mp4?`, `.m3u8?`, 1),
		"placeholder":   strings.Replace(fixture, `https://photovideo.photo.qq.com/1074_exampleVideo1.f0.mp4?dis_k=opaque&dis_t=10`, `https://qzonestyle.gtimg.cn/qzone/app/video/res/404_16x9.mp4`, 1),
		"duplicate":     fixture + fixture,
		"inert script":  `<template>` + fixture + `</template>`,
		"oversized":     strings.Replace(fixture, `"code":0`, `"padding":"`+strings.Repeat("a", maxQzoneScriptBytes)+`","code":0`, 1),
		"unrelated tag": `<video src="https://example.org/unrelated.mp4"></video>` + qzoneEnvelope(`{"code":-4403}`),
	} {
		t.Run(name, func(t *testing.T) {
			got, err := ExtractHTML([]byte(body), page)
			if !errors.Is(err, ErrNoVideo) || got.MediaURL != "" {
				t.Fatalf("ExtractHTML() = %+v, %v", got, err)
			}
		})
	}
	for _, raw := range []string{
		"https://example.org/ugc/share/abc", "https://h5.qzone.qq.com.evil.example/ugc/share/abc", "https://h5.qzone.qq.com/unrelated",
	} {
		if got, err := ExtractHTML([]byte(fixture), parseURL(t, raw)); !errors.Is(err, ErrNoVideo) || got.MediaURL != "" {
			t.Errorf("ExtractHTML(%q) = %+v, %v", raw, got, err)
		}
	}
}
