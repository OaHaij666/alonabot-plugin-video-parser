// Package coordination 在原始群消息上协商处理权，不依赖跨账号一致的消息 ID。
package coordination

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"time"
)

// signals 依次表示报名、多人胜出确认和投递完成。编号是跨实例协议，不按本地配置重排。
type signals struct{ entry, feedback, done int }

// 单作品沿用 AstrBot 万能解析 v2.4.6 的 EmojiLikeArbiter 报名与确认信号。
// 多作品无法由消息级回应推断目标位置，五组标记与单作品通道完全隔离。
var singleLink = signals{289, 124, 320}
var multiLinks = [...]signals{
	{14, 21, 30},
	{180, 182, 212},
	{49, 53, 60},
	{78, 79, 118},
	{269, 271, 307},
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
	minute  int64
	single  bool
}

// New 的时间来自原消息上报，single 取自过滤平台和限制本机额度之前的作品数。
func New(board Board, account string, sent time.Time, single bool) *Contest {
	return &Contest{board: board, account: account, minute: sent.Unix() / 60, single: single}
}

// Claim 由获胜任务独占；退出前调用 Release，发送结果未知时须保留原标记。
type Claim struct {
	contest *Contest
	signals
	acknowledged bool // 仅多人候选实际写过确认表情。
	keep         bool // 结果不明时保留所有在途信号。
	delivered    bool // 已写入完成标记。
}

// Try 已有人报名时只观察，不插队。未获胜时返回需观察的表情，零表示不再补领。
func (c *Contest) Try(ctx context.Context, position int) (claim *Claim, watch int, err error) {
	if position < 1 || position > len(multiLinks) || c.single && position != 1 || c.minute < 0 {
		return nil, 0, errors.New("无效的链接位置或消息时间")
	}
	markers := multiLinks[position-1]
	if c.single {
		markers = singleLink
	}
	// 1. 先查报名再查完成，覆盖对方先标记完成再撤销报名的交接窗口。
	active, err := c.board.Users(ctx, markers.entry)
	if err != nil {
		return nil, 0, err
	}
	done, err := c.board.Users(ctx, markers.done)
	if err != nil || len(done) > 0 {
		return nil, 0, err
	}
	if len(active) > 0 {
		return nil, markers.entry, nil
	}

	// 2. 报名成功才进入传播窗口。未胜出时只撤掉本账号本轮贴出的标记。
	mine := &Claim{contest: c, signals: markers}
	if err = c.board.Add(ctx, mine.entry); err != nil {
		return nil, 0, err
	}
	defer func() {
		if claim == nil {
			err = errors.Join(err, mine.Release(ctx))
		}
	}()
	if err = wait(ctx, time.Second); err != nil {
		return nil, 0, err
	}
	users, err := c.board.Users(ctx, mine.entry)
	if err != nil {
		return nil, 0, err
	}
	order, err := participants(users, c.account)
	if err != nil {
		return nil, 0, err
	}

	// 3. 固定一次参与名单。第一槽偏移为零，多槽依次轮转，递补不重新抽选。
	if len(order) > 1 {
		first := (c.minute + int64(position-1)) % int64(len(order))
		won, e := mine.elect(ctx, order, int(first))
		if e != nil {
			return nil, 0, e
		}
		if !won {
			return nil, mine.entry, nil
		}
	}
	if done, err = c.board.Users(ctx, mine.done); err != nil || len(done) > 0 {
		return nil, 0, err
	}
	return mine, 0, nil
}

// participants 按 QQ 号数值排序去重。读空或看不到自己时不能推断为单人胜出。
func participants(users []string, account string) ([]uint64, error) {
	if !slices.Contains(users, account) {
		return nil, errors.New("无法确认自己的报名表情")
	}
	order := make([]uint64, 0, len(users))
	for _, user := range users {
		id, err := strconv.ParseUint(user, 10, 64)
		if err != nil || id == 0 {
			return nil, errors.New("无效的参与账号")
		}
		order = append(order, id)
	}
	slices.Sort(order)
	return slices.Compact(order), nil
}

// elect 每位候选有 700 毫秒的确认窗口。与只看有无回应的实现不同，本机必须读到自己的唯一确认。
func (m *Claim) elect(ctx context.Context, order []uint64, first int) (bool, error) {
	c := m.contest
	for i := range order {
		self := strconv.FormatUint(order[(first+i)%len(order)], 10) == c.account
		if self {
			if err := c.board.Add(ctx, m.feedback); err != nil {
				return false, err
			}
			m.acknowledged = true
		}
		if err := wait(ctx, 700*time.Millisecond); err != nil {
			return false, err
		}
		users, err := c.board.Users(ctx, m.feedback)
		if err != nil {
			return false, err
		}
		if len(users) > 0 {
			return self && only(users, c.account), nil
		}
		if self {
			return false, errors.New("无法确认自己的胜出表情")
		}
	}
	return false, nil
}

// only 容忍同一账号重复出现，但不接受多个确认者。
func only(users []string, account string) bool {
	return len(users) > 0 && !slices.ContainsFunc(users, func(id string) bool { return id != account })
}

func wait(ctx context.Context, delay time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(delay):
		return nil
	}
}

// Observe 返回是否仍需等待、是否已经完成。只有两者均否且没有错误时才重新裁决。
func (c *Contest) Observe(ctx context.Context, emoji int) (waiting, completed bool, err error) {
	users, err := c.board.Users(ctx, emoji)
	if err != nil || len(users) == 0 {
		return false, false, err
	}
	if c.single {
		done, err := c.board.Users(ctx, singleLink.done)
		return len(done) == 0, len(done) > 0, err
	}
	return true, false, nil
}

// Confirm 在每次实际发送前复核原报名、胜出确认与完成状态，不重新排序。
func (m *Claim) Confirm(ctx context.Context) error {
	c := m.contest
	users, err := c.board.Users(ctx, m.entry)
	if err != nil {
		return err
	}
	if !slices.Contains(users, c.account) {
		return errors.New("发送前认领已失效")
	}
	if m.acknowledged {
		feedback, err := c.board.Users(ctx, m.feedback)
		if err != nil {
			return err
		}
		if !only(feedback, c.account) {
			return errors.New("发送前胜出确认已失效")
		}
	}
	done, err := c.board.Users(ctx, m.done)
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
	m.delivered = true
	m.keep = false
	return nil
}

// Release 先清除本轮确认，再撤销报名。确认撤销失败时保留报名，避免下轮误读旧确认。
func (m *Claim) Release(ctx context.Context) error {
	if m.keep {
		return nil
	}
	if m.acknowledged {
		if err := m.contest.board.Remove(ctx, m.feedback); err != nil {
			return err
		}
	}
	// 对端只查 289，不认识本机完成标记；单链已送达时保留报名，防止迟到的对端再次解析。
	if m.contest.single && m.delivered {
		return nil
	}
	return m.contest.board.Remove(ctx, m.entry)
}
