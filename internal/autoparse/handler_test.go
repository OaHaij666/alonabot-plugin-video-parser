package autoparse

import (
	"strings"
	"testing"
	"time"

	native "github.com/AlonaBot/AlonaBot/contracts/message"
	"github.com/AlonaBot/AlonaBot/sdk/message"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser"
)

func TestQQShareLink(t *testing.T) {
	p := handler{factory: parser.NewFactory()}
	outer := struct {
		Data string `json:"data"`
	}{Data: `{"data":"{\"meta\":{\"detail_1\":{\"qqdocurl\":\"https://b23.tv/demo123?token=private\"}}}"}`}
	card := native.Extension("onebot11", "onebot11.json", 1, outer)
	item, ok := p.messageLink(message.Chain{message.Mention("bot"), card})
	if !ok || item.Platform != "bilibili" || item.SafeURL() != "https://b23.tv/demo123" {
		t.Fatalf("messageLink = %#v, %t", item, ok)
	}
	for _, invalid := range []message.Segment{
		native.Extension("other", "onebot11.json", 1, outer),
		native.Extension("onebot11", "onebot11.json", 2, outer),
		native.Extension("onebot11", "onebot11.json", 1, map[string]string{"desc": "https://b23.tv/demo123"}),
		native.Extension("onebot11", "onebot11.json", 1, map[string]string{"url": "https://b23.tv/demo123", "desc": strings.Repeat("x", maxShareJSON)}),
	} {
		if _, ok := p.messageLink(message.Chain{invalid}); ok {
			t.Error("messageLink accepted an unsupported envelope")
		}
	}
}

func TestJobGate(t *testing.T) {
	var gate jobGate
	now := time.Now()
	one := jobKey{instance: "qq", session: "group:1", video: "video:1"}
	two := jobKey{instance: "qq", session: "group:2", video: "video:1"}
	if got := gate.start(one, 1, now); got != jobStarted {
		t.Fatalf("first start = %v", got)
	}
	if got := gate.start(one, 1, now); got != jobDuplicate {
		t.Errorf("same in-flight request = %v, want duplicate", got)
	}
	if got := gate.start(two, 1, now); got != jobBusy {
		t.Errorf("different request with one slot = %v, want busy", got)
	}
	gate.finish(one, time.Minute)
	if got := gate.start(one, 1, now); got != jobDuplicate {
		t.Errorf("recent request = %v, want duplicate", got)
	}
	if got := gate.start(two, 1, now); got != jobStarted {
		t.Fatalf("different session = %v, want started", got)
	}
	gate.finish(two, 0)
	if got := gate.start(two, 1, now); got != jobStarted {
		t.Fatalf("repeat with zero window = %v, want started", got)
	}
	gate.finish(two, 0)
	if got := gate.start(one, 1, time.Now().Add(2*time.Minute)); got != jobStarted {
		t.Fatalf("expired request = %v, want started", got)
	}
}

func TestVideoStatusWithRejectedCaption(t *testing.T) {
	receipt := &message.SendResult{Status: message.SendPartial, PartResults: []message.PartResult{
		{PartIndex: 0, SegmentIndexes: []uint32{0}, Status: message.PartAccepted},
		{PartIndex: 1, SegmentIndexes: []uint32{0}, Status: message.PartRejected},
	}}
	if got := videoStatus(receipt); got != message.PartAccepted {
		t.Errorf("videoStatus = %v, want accepted", got)
	}
}
