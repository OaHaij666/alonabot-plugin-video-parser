package link

import "testing"

func TestFindSupportedVideoLinks(t *testing.T) {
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
			item, ok := Find(input)
			if !ok || item.Platform != platform {
				t.Fatalf("Find(%q) = %+v, %t", input, item, ok)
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
		if item, ok := Find(input); ok {
			t.Errorf("Find(%q) unexpectedly matched %q", input, item.Platform)
		}
	}
}

func TestSafeURLAndKey(t *testing.T) {
	item, ok := Parse("https://www.bilibili.com/video/BV13x41117TL?p=2&token=test&spm_id_from=source#fragment")
	if !ok {
		t.Fatal("Parse failed")
	}
	if got := item.SafeURL(); got != "https://www.bilibili.com/video/BV13x41117TL?p=2" {
		t.Fatalf("SafeURL = %q", got)
	}
	duplicate, _ := Parse("https://www.bilibili.com/video/BV13x41117TL?p=2&token=test")
	if item.Key() != duplicate.Key() {
		t.Fatal("tracking query changed the key")
	}
}
