package delivery

import (
	"testing"

	"github.com/AlonaBot/AlonaBot/sdk/message"
)

func TestVideoStatusWithRejectedCaption(t *testing.T) {
	receipt := &message.SendResult{Status: message.SendPartial, PartResults: []message.PartResult{
		{PartIndex: 0, SegmentIndexes: []uint32{0}, Status: message.PartAccepted},
		{PartIndex: 1, SegmentIndexes: []uint32{0}, Status: message.PartRejected},
	}}
	if got := videoStatus(receipt); got != message.PartAccepted {
		t.Errorf("videoStatus = %v, want accepted", got)
	}
}

func TestExplicitRejection(t *testing.T) {
	if !explicitRejection(&message.SendResult{Status: message.SendRejected}) {
		t.Fatal("missing explicit rejection")
	}
	for _, r := range []*message.SendResult{
		nil, {}, {Status: message.SendUnknown},
		{Status: message.SendPartial, PartResults: []message.PartResult{{Status: message.PartRejected}}},
		{Status: message.SendRejected, PartResults: []message.PartResult{{Status: message.PartRejected, PlatformMessageIDs: []string{"confirmed"}}}},
		{Status: message.SendRejected, PlatformMessageIDs: []string{"confirmed"}},
		{Status: message.SendRejected, PartResults: []message.PartResult{{Status: message.PartUnknown}}},
	} {
		if explicitRejection(r) {
			t.Fatalf("uncertain outcome allowed a duplicate: %+v", r)
		}
	}
}
