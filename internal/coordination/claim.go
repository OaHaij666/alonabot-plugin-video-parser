// Package coordination 在原始群消息上按链接位置协商处理权，不依赖跨账号一致的消息 ID。
package coordination

import (
	"context"
	"errors"
	"math/rand/v2"
	"slices"
	"strconv"
	"time"
)

// 表情是跨实例协议的一部分。候选按优先级排列，完成标记和其他槽位均不得复用。
var pools = [...]struct {
	candidates []int
	done       int
}{
	{[]int{14, 21, 12, 13, 28, 29, 30, 16, 20, 4}, 330},
	{[]int{172, 180, 182, 193, 212}, 329},
	{[]int{49, 53, 60, 63, 114}, 124},
	{[]int{78, 79, 99, 118, 201}, 331},
	{[]int{260, 269, 271, 277, 307}, 320},
}

// Board 只操作当前账号看到的同一条原消息。读失败必须与空列表区分。
type Board interface {
	Users(context.Context, int) ([]string, error)
	Add(context.Context, int) error
	Remove(context.Context, int) error
}

// Contest 绑定一个账号在一条消息上的竞争。每次尝试只竞争一个位置。
type Contest struct {
	board   Board
	account string
	pick    func(int) int
	settle  time.Duration
}

// New 创建一轮消息协商。短暂等待用于传播回应，不视为平台一致性保证。
func New(board Board, account string) *Contest {
	return &Contest{board, account, rand.IntN, 800 * time.Millisecond}
}

// Claim 由获胜任务独占；退出前调用 Release，发送结果未知时须保留原标记。
type Claim struct {
	contest     *Contest
	emoji, done int
	keep        bool
}

// Try 先检查已有认领，再随机竞争。未获胜时返回需观察的表情；零表示已完成。
func (c *Contest) Try(ctx context.Context, position int) (claim *Claim, watch int, err error) {
	if position < 1 || position > len(pools) {
		return nil, 0, errors.New("无效的链接位置")
	}
	pool := pools[position-1]
	// 1. 迟到者不抢占已在处理的位置。扫描结束再查完成标记，覆盖先完成后撤销的切换。
	for _, id := range pool.candidates {
		users, e := c.board.Users(ctx, id)
		if e != nil {
			return nil, 0, e
		}
		if len(users) > 0 {
			return nil, id, nil
		}
	}
	if users, e := c.board.Users(ctx, pool.done); e != nil || len(users) > 0 {
		return nil, 0, e
	}

	// 2. 只有确认贴出才进入裁决；失败或落选只撤自己的这一次回应。
	rank := c.pick(len(pool.candidates))
	mine := &Claim{contest: c, emoji: pool.candidates[rank], done: pool.done}
	if err = c.board.Add(ctx, mine.emoji); err != nil {
		return nil, 0, err
	}
	defer func() {
		if claim == nil {
			err = errors.Join(err, mine.Release(ctx))
		}
	}()
	select {
	case <-ctx.Done():
		return nil, 0, ctx.Err()
	case <-time.After(c.settle):
	}

	// 3. 只需查询能胜过自己的表情；同表情按 QQ 号数值比较，不能按字符串排序。
	for _, id := range pool.candidates[:rank] {
		users, e := c.board.Users(ctx, id)
		if e != nil {
			return nil, 0, e
		}
		if len(users) > 0 {
			return nil, id, nil
		}
	}
	users, e := c.board.Users(ctx, mine.emoji)
	if e != nil {
		return nil, 0, e
	}
	if !slices.Contains(users, c.account) {
		return nil, 0, errors.New("无法确认自己的竞争表情")
	}
	self, _ := strconv.ParseUint(c.account, 10, 64)
	for _, user := range users {
		if n, _ := strconv.ParseUint(user, 10, 64); n < self {
			return nil, mine.emoji, nil
		}
	}
	if users, e := c.board.Users(ctx, pool.done); e != nil || len(users) > 0 {
		return nil, 0, e
	}
	return mine, 0, nil
}

// Released 仅在观察到原竞争表情消失后允许重新参与完整裁决，超时不能证明对方已离线。
func (c *Contest) Released(ctx context.Context, emoji int) (bool, error) {
	users, err := c.board.Users(ctx, emoji)
	return err == nil && len(users) == 0, err
}

// Confirm 在每次实际发送前复核原认领与完成状态，不因迟到的竞争者重新抽签。
func (m *Claim) Confirm(ctx context.Context) error {
	users, err := m.contest.board.Users(ctx, m.emoji)
	if err != nil {
		return err
	}
	if !slices.Contains(users, m.contest.account) {
		return errors.New("发送前认领已失效")
	}
	done, err := m.contest.board.Users(ctx, m.done)
	if err != nil {
		return err
	}
	if len(done) > 0 {
		return errors.New("发送前发现链接已完成")
	}
	return ctx.Err()
}

// Hold 在可能已送达时阻止补领。仅明确送达且完成标记写入成功，才允许撤销竞争表情。
func (m *Claim) Hold(ctx context.Context, confirmed bool) error {
	m.keep = true
	if !confirmed {
		return nil
	}
	if err := m.contest.board.Add(ctx, m.done); err != nil {
		return err
	}
	m.keep = false
	return nil
}

// Release 撤销自己的竞争表情；不会撤掉完成标记或其他账号的回应。
func (m *Claim) Release(ctx context.Context) error {
	if m.keep {
		return nil
	}
	return m.contest.board.Remove(ctx, m.emoji)
}
