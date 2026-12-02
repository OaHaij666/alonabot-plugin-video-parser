package preview

import (
	"errors"
	"strings"
	"testing"
	"time"
)

const douyinFixtureID = "7701066819309817151"

const douyinFixtureScript = `window._ROUTER_DATA = {
  "loaderData": {
    "video_(id)/page": {
      "itemId": "7701066819309817151",
      "videoInfoRes": {"item_list": [
        {"aweme_id":"7701066819309817152","desc":"Another video"},
        {
          "aweme_id":"7701066819309817151",
          "desc":" A public video ",
          "author":{"nickname":" Example author "},
          "video":{"duration":12345,"play_addr":{"url_list":[
            "https://aweme.snssdk.com/aweme/v1/play/?video_id=other",
            "https://aweme.snssdk.com.example.org/aweme/v1/playwm/?video_id=other",
            "http://aweme.snssdk.com/aweme/v1/playwm/?video_id=other",
            "https://aweme.snssdk.com:443/aweme/v1/playwm/?video_id=other",
            "https://user@aweme.snssdk.com/aweme/v1/playwm/?video_id=other",
            "https://aweme.snssdk.com/aweme/v1/playwm/?video_id=fixture\u0026ratio=720p\u0026extra=a%2Bb"
          ]}}
        }
      ]}
    }
  }
};`

func TestDouyinVideo(t *testing.T) {
	page := []byte(`<html><head><script type="text/javascript">` + douyinFixtureScript + `</script></head></html>`)
	got, err := DouyinVideo(page, douyinFixtureID)
	want := Result{
		Title:    "A public video",
		Author:   "Example author",
		Duration: 12345 * time.Millisecond,
		MediaURL: "https://aweme.snssdk.com/aweme/v1/playwm/?video_id=fixture&ratio=720p&extra=a%2Bb",
	}
	if err != nil || got != want {
		t.Fatalf("DouyinVideo() = %+v, %v; want %+v", got, err, want)
	}
}

func TestDouyinVideoRejectsUnmatchedSource(t *testing.T) {
	for _, tc := range []struct {
		name, page string
		metadata   bool
	}{
		{"loader ID mismatch", `<script>` + strings.Replace(douyinFixtureScript, `"itemId": "`+douyinFixtureID+`"`, `"itemId": "7701066819309817152"`, 1) + `</script>`, false},
		{"aweme ID mismatch", `<script>` + strings.Replace(douyinFixtureScript, `"aweme_id":"`+douyinFixtureID+`"`, `"aweme_id":"7701066819309817152"`, 1) + `</script>`, false},
		{"unexpected route", `<script>` + strings.Replace(douyinFixtureScript, `video_(id)/page`, `note_(id)/page`, 1) + `</script>`, false},
		{"non-JSON assignment", `<script>` + douyinFixtureScript + ` window.extra = true;</script>`, false},
		{"template script", `<template><script>` + douyinFixtureScript + `</script></template>`, false},
		{"duplicate script", `<script>` + douyinFixtureScript + `</script><script>` + douyinFixtureScript + `</script>`, false},
		{"no watermarked HTTPS source", `<script>` + strings.Replace(douyinFixtureScript, `/playwm/?video_id=fixture`, `/play/?video_id=fixture`, 1) + `</script>`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := DouyinVideo([]byte(tc.page), douyinFixtureID)
			if !errors.Is(err, ErrNoVideo) || got.MediaURL != "" || (got.Title != "") != tc.metadata {
				t.Fatalf("DouyinVideo() = %+v, %v", got, err)
			}
		})
	}
}
