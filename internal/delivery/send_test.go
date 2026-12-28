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
