package coordination

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// group 模拟同一原消息，账号之间只共享平台回应，不共享任务状态。
type group struct {
	sync.Mutex
	likes map[int][]string
}

type account struct {
	*group
	id                  string
	beforeAdd, afterAdd func()
	readErr             error
}

func (a *account) Users(_ context.Context, emoji int) ([]string, error) {
	a.Lock()
	defer a.Unlock()
	return slices.Clone(a.likes[emoji]), a.readErr
}
func (a *account) Add(_ context.Context, emoji int) error {
	if a.beforeAdd != nil {
		a.beforeAdd()
	}
	a.Lock()
	a.likes[emoji] = append(a.likes[emoji], a.id)
	a.Unlock()
	if a.afterAdd != nil {
		a.afterAdd()
	}
	return nil
}
func (a *account) Remove(_ context.Context, emoji int) error {
	a.Lock()
	defer a.Unlock()
	a.likes[emoji] = slices.DeleteFunc(a.likes[emoji], func(s string) bool { return s == a.id })
	return nil
}

func TestConcurrentElection(t *testing.T) {
	for _, tc := range []struct {
		name     string
		single   bool
		minute   int64
		position int
		winner   string
	}{
		{"单链接按数值排序", true, 2, 1, "99"}, {"单链接下一分钟轮转", true, 3, 1, "100"},
		{"多链接首位", false, 2, 1, "99"}, {"多链接次位轮转", false, 2, 2, "100"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				g := &group{likes: map[int][]string{}}
				// 两个账号必须先完成空列表检查，不能让一个账号先占位导致另一个直接退出。
				var ready, workers sync.WaitGroup
				ready.Add(2)
				wins := make(chan *Claim, 2)
				for _, id := range []string{"100", "99"} {
					workers.Go(func() {
						var once sync.Once
						a := &account{group: g, id: id, beforeAdd: func() { once.Do(func() { ready.Done(); ready.Wait() }) }}
						c := New(a, id, time.Unix(tc.minute*60+59, 0), tc.single)
						claim, _, err := c.Try(t.Context(), tc.position)
						if err != nil {
							t.Error(err)
						}
						if claim != nil {
							wins <- claim
						}
					})
				}
				workers.Wait()
				close(wins)
				if len(wins) != 1 {
					t.Fatalf("获胜数 %d", len(wins))
				}
				got := <-wins
				if got.contest.account != tc.winner || !slices.Equal(g.likes[got.entry], []string{tc.winner}) || !slices.Equal(g.likes[got.feedback], []string{tc.winner}) {
					t.Fatalf("错误的胜者或未退出：%v", g.likes)
				}
				if tc.single && (got.entry != 289 || got.feedback != 124) {
					t.Fatal("兼容标记错误")
				}
				if err := got.Confirm(t.Context()); err != nil {
					t.Fatal(err)
				}
				if err := got.Release(t.Context()); err != nil || len(g.likes[got.entry])+len(g.likes[got.feedback]) != 0 {
					t.Fatal("明确失败应释放两种标记", err)
				}
			})
		})
	}
}

func TestSingleLinkInterop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		g := &group{likes: map[int][]string{289: {"99"}}}
		a := &account{group: g, id: "100"}
		c := New(a, a.id, time.Unix(120, 0), true)
		if m, watch, err := c.Try(ctx, 1); m != nil || watch != 289 || err != nil {
			t.Fatal("未向已有报名让出解析权")
		}
		delete(g.likes, 289)
		start := time.Now()
		m, _, err := c.Try(ctx, 1)
		if err != nil || m == nil || len(g.likes[124]) != 0 || time.Since(start) != time.Second {
			t.Fatal("单人路径不应发送胜出确认", err)
		}
		if err = m.Release(ctx); err != nil {
			t.Fatal(err)
		}
		// 对端报名列表重复且乱序；第一候选未确认时，本机等到第二轮再处理。
		a.afterAdd = func() { g.likes[289] = []string{"100", "99", "99"} }
		start = time.Now()
		m, _, err = c.Try(ctx, 1)
		if err != nil || m == nil || time.Since(start) != 2400*time.Millisecond {
			t.Fatal("未按固定窗口递补", err)
		}
		delete(g.likes, 124)
		if m.Confirm(ctx) == nil {
			t.Fatal("已失去确认仍允许发送")
		}
		g.likes[289] = []string{"99"}
		g.likes[124] = []string{"99"}
		a.afterAdd = nil
		multi := New(a, a.id, time.Unix(120, 0), false)
		if m, _, err = multi.Try(ctx, 3); m == nil || err != nil {
			t.Fatal("外部消息级信号不应影响第三槽", err)
		}
	})
}

func TestSingleCompletionKeepsExternalMarker(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		g := &group{likes: map[int][]string{}}
		c := New(&account{group: g, id: "9"}, "9", time.Unix(60, 0), true)
		m, _, err := c.Try(ctx, 1)
		if err != nil || m == nil {
			t.Fatal("未获得单链认领", err)
		}
		if err := m.Hold(ctx, true); err != nil {
			t.Fatal(err)
		}
		if err := m.Release(ctx); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(g.likes[289], []string{"9"}) {
			t.Fatal("外部插件无法识别已处理消息")
		}
		if waiting, done, err := c.Observe(ctx, 289); err != nil || waiting || !done {
			t.Fatal("单链完成后仍等待补领", err)
		}
	})
}

func TestIndependentSlotsAndTakeover(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		g := &group{likes: map[int][]string{}}
		one := New(&account{group: g, id: "1"}, "1", time.Unix(60, 0), false)
		two := New(&account{group: g, id: "2"}, "2", time.Unix(60, 0), false)

		take := func(c *Contest, n int) *Claim {
			t.Helper()
			m, _, err := c.Try(ctx, n)
			if m == nil || err != nil {
				t.Fatalf("位置 %d: %v", n, err)
			}
			return m
		}
		third, first := take(one, 3), take(two, 1)
		if m, watch, err := two.Try(ctx, 3); err != nil || m != nil || watch != third.entry {
			t.Fatal("迟到者抢占了在途位置")
		}
		for _, err := range []error{first.Confirm(ctx), first.Hold(ctx, true), first.Release(ctx), third.Release(ctx)} {
			if err != nil {
				t.Fatal(err)
			}
		}
		if m, watch, err := one.Try(ctx, 1); m != nil || watch != 0 || err != nil {
			t.Fatal("已完成位置被重放")
		}
		second := take(one, 2)
		retry := take(two, 3)
		if third.Confirm(ctx) == nil || retry.Confirm(ctx) != nil {
			t.Fatal("原持有者释放后仍可发送或补领失败")
		}
		if err := second.Hold(ctx, false); err != nil {
			t.Fatal(err)
		}
		if err := second.Release(ctx); err != nil {
			t.Fatal(err)
		}
		if m, watch, err := two.Try(ctx, 2); m != nil || watch == 0 || err != nil {
			t.Fatal("未知结果被补发")
		}
	})
}

func TestSignalsAndQueryFailure(t *testing.T) {
	seen := map[int]bool{}
	for _, group := range append([]signals{singleLink}, multiLinks[:]...) {
		for _, id := range []int{group.entry, group.feedback, group.done} {
			if id <= 0 || seen[id] {
				t.Fatal("无效或复用标记", id)
			}
			seen[id] = true
		}
	}
	if len(seen) != 18 {
		t.Fatal(len(seen))
	}
	g := &group{likes: map[int][]string{}}
	c := New(&account{group: g, id: "1", readErr: errors.New("查询失败")}, "1", time.Unix(60, 0), false)
	if m, _, err := c.Try(t.Context(), 1); err == nil || m != nil || len(g.likes) != 0 {
		t.Fatal("查询失败不得当作无人认领")
	}
}
