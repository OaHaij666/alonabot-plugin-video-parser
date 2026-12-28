package parser

import (
	"testing"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
)

func match(raw string) (link.Link, bool) {
	_, item, err := NewFactory().GetByURL(raw)
	return item, err == nil
}

func TestFindSupportedVideoLinks(t *testing.T) {
	factory := NewFactory()
	for platform, input := range map[string]string{
		"bilibili":  "看看 BV13x41117TL?p=2",
		"acfun":     "ac35457073",
		"douyin":    "复制打开抖音 https://v.douyin.com/xYz123/，看视频",
		"kuaishou":  "https://v.m.chenzhongtech.com/fw/long-video/3xiskijer2ktxcc",
		"qzone":     "https://h5.qzone.qq.com/ugc/share?sid=demo",
		"channels":  "https://channels.weixin.qq.com/finder-preview/pages/sph?id=demo",
		"weibo":     "https://video.weibo.com/show?fid=1034:4797699866951785",
		"xhs":       "https://www.xiaohongshu.com/explore/abc123?xsec_token=demo",
		"heybox":    "https://www.xiaoheihe.cn/app/bbs/link/196145343",
		"zhihu":     "https://zhuanlan.zhihu.com/p/1234",
		"tiktok":    "https://www.tiktok.com/@example/video/6984138651336838402",
		"youtube":   "https://youtu.be/YE7VzlLtp-4",
		"instagram": "https://www.instagram.com/reel/Chunk8-jurw/",
		"twitter":   "https://x.com/example/status/719944021058060289",
	} {
		t.Run(platform, func(t *testing.T) {
			item, ok := link.Find(input, match)
			if !ok || item.Platform != platform {
				t.Fatalf("Find(%q) = %+v, %t", input, item, ok)
			}
			count := 0
			for _, p := range factory.Parsers() {
				if _, matches := p.Match(item.URL); matches {
					count++
				}
			}
			if count != 1 {
				t.Fatalf("%s matched %d parsers", input, count)
			}
		})
	}
}

func TestFindRejectsUnrelatedURLs(t *testing.T) {
	for _, input := range []string{
		"https://www.bilibili.com.evil.example/video/BV13x41117TL",
		"https://user@www.bilibili.com/video/BV13x41117TL",
		"https://www.bilibili.com:7650/video/BV13x41117TL",
		"https://example.com/watch?v=BV13x41117TL",
		"https://live.bilibili.com/1234",
		"https://www.youtube.com/playlist?list=example",
		"https://www.tiktok.com/@example/photo/6984138651336838402",
	} {
		if item, ok := link.Find(input, match); ok {
			t.Errorf("Find(%q) unexpectedly matched %q", input, item.Platform)
		}
	}
}

func TestSafeURLAndKey(t *testing.T) {
	item, ok := match("https://www.bilibili.com/video/BV13x41117TL?p=2&token=test&spm_id_from=source#fragment")
	if !ok {
		t.Fatal("Parse failed")
	}
	if got := item.SafeURL(); got != "https://www.bilibili.com/video/BV13x41117TL?p=2" {
		t.Fatalf("SafeURL = %q", got)
	}
	duplicate, _ := match("https://www.bilibili.com/video/BV13x41117TL?p=2&token=test")
	if item.Key() != duplicate.Key() {
		t.Fatal("tracking query changed the key")
	}
}

func TestPlatformPages(t *testing.T) {
	f := NewFactory()
	for _, tc := range []struct{ raw, want string }{
		{"https://www.youtube.com/watch?v=YE7VzlLtp-4&list=demo&index=3", "https://www.youtube.com/watch?v=YE7VzlLtp-4"},
		{"https://www.douyin.com/?modal_id=123456", "https://www.douyin.com/video/123456"},
		{"https://m.acfun.cn/v/ac35457073", "https://www.acfun.cn/v/ac35457073"},
	} {
		item, ok := f.FindResolvable("https://weixin.qq.com/sph/example " + tc.raw)
		if !ok {
			t.Fatal(tc.raw)
		}
		p, err := f.GetByName(item.Platform)
		if err != nil || p != item.Parser {
			t.Fatalf("unexpected parser for %s", tc.raw)
		}
		page, err := item.Page(item.URL)
		if err != nil || page.String() != tc.want || item.URL.String() != tc.raw {
			t.Fatalf("%s: page %v, original %v, err %v", tc.raw, page, item.URL, err)
		}
	}
}

func TestShortLinkRejectsOtherPlatform(t *testing.T) {
	_, item, err := NewFactory().GetByURL("https://b23.tv/example")
	if err != nil {
		t.Fatal(err)
	}
	other, _ := link.URL("https://youtu.be/YE7VzlLtp-4")
	if _, err := item.Page(other); err == nil {
		t.Fatal("accepted cross-platform redirect")
	}
}

func TestPublicShareShellsRemainRecognitionOnly(t *testing.T) {
	f := NewFactory()
	for _, raw := range []string{"https://weixin.qq.com/sph/AuCZlx1A3C", "https://channels.weixin.qq.com/finder-preview/pages/sph?id=AKYKNxmZVb", "https://www.xiaoheihe.cn/app/bbs/link/187550351", "https://www.xiaoheihe.cn/bbs/post_share?link_id=31607282a342"} {
		p, _, err := f.GetByURL(raw)
		if err != nil || p.CanResolve() {
			t.Fatal("public share shell must remain recognition only")
		}
		if _, ok := f.ResolvableURL(raw); ok {
			t.Fatal("share shell triggered a download")
		}
	}
}
