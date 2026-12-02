package video

import (
	"net/url"
	"strings"
	"testing"
)

func TestParseHLS(t *testing.T) {
	base, err := url.Parse("https://media.example.org/clip/list.m3u8")
	if err != nil {
		t.Fatal(err)
	}
	segments, seconds, err := parseHLS(strings.NewReader("#EXTM3U\n#EXT-X-VERSION:3\n#EXTINF:4.25,\npart-a.ts\n#EXTINF:2.75,\n/part-b.ts\n#EXT-X-ENDLIST\n"), base)
	if err != nil || seconds != 7 || len(segments) != 2 || segments[0].Path != "/clip/part-a.ts" || segments[1].Path != "/part-b.ts" {
		t.Fatalf("parseHLS = %v, %v, %v", segments, seconds, err)
	}
	for name, input := range map[string]string{
		"live":        "#EXTINF:1,\na.ts\n",
		"encrypted":   "#EXT-X-KEY:METHOD=AES-128,URI=\"key\"\n#EXTINF:1,\na.ts\n#EXT-X-ENDLIST\n",
		"master":      "#EXT-X-STREAM-INF:BANDWIDTH=1000\na.m3u8\n#EXT-X-ENDLIST\n",
		"local":       "#EXTINF:1,\nhttp://127.0.0.1/a.ts\n#EXT-X-ENDLIST\n",
		"no duration": "a.ts\n#EXT-X-ENDLIST\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, err := parseHLS(strings.NewReader("#EXTM3U\n"+input), base); err == nil {
				t.Fatal("accepted unsupported HLS playlist")
			}
		})
	}
}
