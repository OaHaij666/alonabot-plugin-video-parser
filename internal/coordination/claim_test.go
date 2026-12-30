package coordination

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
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
	for _, test := range []struct {
		name   string
		rank   int
		winner string
	}{{"表情优先", 0, "100"}, {"平局按数值", 1, "99"}} {
		t.Run(test.name, func(t *testing.T) {
			g := &group{likes: map[int][]string{}}
			// 两边先完成空列表检查，再同时贴出，确保覆盖双方都收到成功回执的情形。
			var ready, posted, workers sync.WaitGroup
			ready.Add(2)
			posted.Add(2)
			wins := make(chan *Claim, 2)
			for id, rank := range map[string]int{"100": test.rank, "99": 1} {
				workers.Go(func() {
					a := &account{group: g, id: id, beforeAdd: func() { ready.Done(); ready.Wait() }, afterAdd: func() { posted.Done(); posted.Wait() }}
					c := New(a, id)
					c.settle = 0
					c.pick = func(int) int { return rank }
					claim, _, err := c.Try(t.Context(), 1)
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
			if got.contest.account != test.winner || !slices.Equal(g.likes[got.emoji], []string{test.winner}) {
				t.Fatalf("错误的胜者或未退出：%v", g.likes)
			}
		})
	}
}

func TestIndependentSlotsAndTakeover(t *testing.T) {
	ctx := t.Context()
	g := &group{likes: map[int][]string{}}
	one := New(&account{group: g, id: "1"}, "1")
	two := New(&account{group: g, id: "2"}, "2")
	one.settle = 0
	two.settle = 0
	take := func(c *Contest, n int) *Claim {
		t.Helper()
		m, _, err := c.Try(ctx, n)
		if m == nil || err != nil {
			t.Fatalf("位置 %d: %v", n, err)
		}
		return m
	}
	third, first := take(one, 3), take(two, 1)
	if m, watch, err := two.Try(ctx, 3); err != nil || m != nil || watch != third.emoji {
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
}

func TestPoolsAndQueryFailure(t *testing.T) {
	seen := map[int]bool{}
	for i, pool := range pools {
		if len(pool.candidates) != []int{10, 5, 5, 5, 5}[i] {
			t.Fatal("候选数量异常")
		}
		for _, id := range append(slices.Clone(pool.candidates), pool.done) {
			if seen[id] {
				t.Fatal("复用表情", id)
			}
			seen[id] = true
		}
	}
	if len(seen) != 35 {
		t.Fatal(len(seen))
	}
	g := &group{likes: map[int][]string{}}
	c := New(&account{group: g, id: "1", readErr: errors.New("查询失败")}, "1")
	if m, _, err := c.Try(t.Context(), 1); err == nil || m != nil || len(g.likes) != 0 {
		t.Fatal("查询失败不得当作无人认领")
	}
}
