package ytdlp

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestExtractorMetadata(t *testing.T) {
	const sample = `{"title":"Title","uploader":null,"channel":"Channel","duration":1.25,"is_live":null,"formats":[{"url":"https://media.example/video","protocol":"https","ext":"mp4","vcodec":"avc1.64001F","acodec":"mp4a.40.2","tbr":1000,"height":720,"filesize":null,"http_headers":{"User-Agent":"helper","Cookie":"secret","Authorization":"secret","Referer":"https://www.example.org/page?secret=token"}}]}`
	var meta Metadata
	if err := json.Unmarshal([]byte(sample), &meta); err != nil {
		t.Fatal(err)
	}
	if meta.Seconds.String() != "1.25" || len(meta.Formats) != 1 {
		t.Fatalf("unexpected parsed metadata %+v", meta)
	}
	f := meta.Formats[0]
	if f.Protocol != "https" || f.VCodec != "avc1.64001F" || f.ACodec != "mp4a.40.2" {
		t.Fatalf("expected direct AVC/AAC, got %+v", f)
	}
	if want := (http.Header{"User-Agent": {"helper"}, "Referer": {"https://www.example.org/"}}); len(f.Headers) != len(want) || f.Headers.Get("User-Agent") != want.Get("User-Agent") || f.Headers.Get("Referer") != want.Get("Referer") {
		t.Fatalf("unexpected forwarded headers %v", f.Headers)
	}
}
