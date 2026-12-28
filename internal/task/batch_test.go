package task

import (
	"slices"
	"testing"
	"time"
)

func TestBatchUsesOneSlotAndReservesPendingLinks(t *testing.T) {
	var runner Runner
	one, two, other := jobKey{video: "one"}, jobKey{video: "two"}, jobKey{video: "other"}
	now := time.Now()
	got := runner.jobs.startMany([]jobKey{one, two, one}, 1, now)
	if !slices.Equal(got, []jobState{jobStarted, jobStarted, jobDuplicate}) {
		t.Fatal(got)
	}
	if n, _ := runner.Snapshot(); n != 1 {
		t.Fatalf("running=%d", n)
	}
	runner.jobs.finish(one, time.Minute)
	if runner.jobs.start(two, 1, now) != jobDuplicate || runner.jobs.start(other, 1, now) != jobBusy {
		t.Fatal("未处理完的批次应继续占用名额并拦截在途重复项")
	}
	runner.jobs.finish(two, 0)
	if n, _ := runner.Snapshot(); n != 0 {
		t.Fatal("批次已结束但仍占用名额")
	}
	if got := runner.jobs.startMany([]jobKey{one, two}, 1, now); !slices.Equal(got, []jobState{jobDuplicate, jobStarted}) {
		t.Fatal(got)
	}
	runner.jobs.finish(two, 0)
}
