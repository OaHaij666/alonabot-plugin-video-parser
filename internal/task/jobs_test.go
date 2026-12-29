package task

import (
	"testing"
	"time"
)

func TestDynamicAndOriginalShareJobGate(t *testing.T) {
	var gate jobGate
	now := time.Now()
	dynamic := jobKey{"qq", "room", "dynamic:1"}
	original := jobKey{"qq", "room", "bv123:1"}
	if gate.start(dynamic, 1, now) != jobStarted || !gate.rekey(dynamic, original, now) {
		t.Fatal("动态应复用自己的名额切换到稿件键")
	}
	if gate.start(original, 1, now) != jobDuplicate {
		t.Fatal("原稿件应处于在途状态")
	}
	gate.finish(original, time.Minute)
	if gate.start(dynamic, 1, now) != jobStarted || gate.rekey(dynamic, original, now) {
		t.Fatal("动态不能绕过原稿件冷却")
	}
	gate.finish(dynamic, 0)
	if gate.start(original, 1, now.Add(2*time.Minute)) != jobStarted {
		t.Fatal("冷却结束后应可重试")
	}
}

func TestLowerConcurrencyKeepsRunningBatches(t *testing.T) {
	var gate jobGate
	now := time.Now()
	a, b, c := jobKey{video: "a"}, jobKey{video: "b"}, jobKey{video: "c"}
	if gate.start(a, 2, now) != jobStarted || gate.start(b, 2, now) != jobStarted {
		t.Fatal("启动两个批次失败")
	}
	if gate.start(c, 1, now) != jobBusy || gate.running != 2 {
		t.Fatal("调低上限不应中断在途批次")
	}
	gate.finish(a, time.Minute)
	if gate.start(c, 1, now) != jobBusy {
		t.Fatal("达到新上限时不应启动批次")
	}
	gate.finish(b, 0)
	if gate.start(a, 1, now) != jobDuplicate || gate.start(c, 1, now) != jobStarted {
		t.Fatal("并发恢复后旧冷却仍应生效")
	}
	gate.finish(c, 0)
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
