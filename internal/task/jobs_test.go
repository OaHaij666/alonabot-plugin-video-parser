package task

import (
	"testing"
	"time"
)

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
