package qrcode

import "math/bits"

// matrix 分开记录模块颜色和功能模块位置；功能模块不能写入码字或应用掩模。
type matrix struct {
	dark     [size][size]bool
	function [size][size]bool
}

func (m *matrix) setFunction(x, y int, dark bool) {
	m.dark[y][x], m.function[y][x] = dark, true
}

// drawFunctions 写入与内容无关的图样，并为格式信息预留位置。
func (m *matrix) drawFunctions() {
	// 1. 绘制定位图样之间的时序线。
	for i := 8; i < size-8; i++ {
		m.setFunction(6, i, i%2 == 0)
		m.setFunction(i, 6, i%2 == 0)
	}

	// 2. 绘制三个角的定位图样和分隔线，以及六处可覆盖时序线的校正图样。
	m.drawFinder(3, 3)
	m.drawFinder(size-4, 3)
	m.drawFinder(3, size-4)
	for _, y := range [...]int{6, 26, 46} {
		for _, x := range [...]int{6, 26, 46} {
			if (x == 6 && y != 26) || (x == 46 && y == 6) {
				continue // 此处已有定位图样。
			}
			for dy := -2; dy <= 2; dy++ {
				for dx := -2; dx <= 2; dx++ {
					d := max(dx, -dx, dy, -dy)
					m.setFunction(x+dx, y+dy, d != 1)
				}
			}
		}
	}

	// 3. 写入两份版本信息，先按掩模 0 写格式信息以标记这些位置。
	versionBits := bch(version, 12, 0x1f25)
	for i := range 18 {
		a, b := size-11+i%3, i/3
		m.setFunction(a, b, bit(versionBits, i))
		m.setFunction(b, a, bit(versionBits, i))
	}
	m.drawFormat(0)
}

// drawFinder 绘制以 cx、cy 为中心的定位图样及周围的一模块白色分隔线。
func (m *matrix) drawFinder(cx, cy int) {
	for y := max(0, cy-4); y <= min(size-1, cy+4); y++ {
		for x := max(0, cx-4); x <= min(size-1, cx+4); x++ {
			d := max(x-cx, cx-x, y-cy, cy-y)
			m.setFunction(x, y, d != 2 && d != 4)
		}
	}
}

// drawFormat 以 L 级纠错和给定的掩模编号写入两份格式信息及固定深色模块。
func (m *matrix) drawFormat(mask int) {
	format := bch(0b01000|mask, 10, 0x537) ^ 0x5412
	for i := range 6 {
		m.setFunction(8, i, bit(format, i))
	}
	m.setFunction(8, 7, bit(format, 6))
	m.setFunction(8, 8, bit(format, 7))
	m.setFunction(7, 8, bit(format, 8))
	for i := 9; i < 15; i++ {
		m.setFunction(14-i, 8, bit(format, i))
	}

	for i := range 8 {
		m.setFunction(size-1-i, 8, bit(format, i))
	}
	for i := 8; i < 15; i++ {
		m.setFunction(8, size-15+i, bit(format, i))
	}
	m.setFunction(8, size-8, true)
}

// bch 在原始值之后附上 degree 位多项式余数。
func bch(value, degree, divisor int) int {
	encoded := value << degree
	remainder := encoded
	for shift := bits.Len(uint(value)) - 1; shift >= 0; shift-- {
		if bit(remainder, degree+shift) {
			remainder ^= divisor << shift
		}
	}
	return encoded | remainder
}

func bit(value, index int) bool { return (value>>index)&1 != 0 }

// placeCodewords 要求功能模块已标记；从右下角沿列对交替向上、向下放位。
func (m *matrix) placeCodewords(words [totalWords]byte) {
	i, up := 0, true
	for right := size - 1; right > 0; right -= 2 {
		if right == 6 {
			right-- // x=6 列是时序线，不属于任何列对。
		}
		for row := range size {
			y := row
			if up {
				y = size - 1 - row
			}
			for x := right; x >= right-1; x-- {
				if !m.function[y][x] {
					m.dark[y][x] = bit(int(words[i/8]), 7-i%8)
					i++
				}
			}
		}
		up = !up
	}
}

// bestMask 从未应用掩模的矩阵生成八种候选；同分时保留编号最小者。
func (m *matrix) bestMask() matrix {
	var best matrix
	bestPenalty := 0
	for mask := range 8 {
		candidate := *m
		for y := range size {
			for x := range size {
				if !candidate.function[y][x] && maskAt(mask, x, y) {
					candidate.dark[y][x] = !candidate.dark[y][x]
				}
			}
		}
		candidate.drawFormat(mask)
		if score := candidate.penalty(); mask == 0 || score < bestPenalty {
			best, bestPenalty = candidate, score
		}
	}
	return best
}

// maskAt 返回指定位置是否应当反转；mask 必须在 0 到 7 之间。
func maskAt(mask, x, y int) bool {
	switch mask {
	case 0:
		return (x+y)%2 == 0
	case 1:
		return y%2 == 0
	case 2:
		return x%3 == 0
	case 3:
		return (x+y)%3 == 0
	case 4:
		return (y/2+x/3)%2 == 0
	case 5:
		return x*y%2+x*y%3 == 0
	case 6:
		return (x*y%2+x*y%3)%2 == 0
	default: // 7
		return ((x+y)%2+x*y%3)%2 == 0
	}
}

// penalty 对连续同色、同色 2×2 块、类似定位图样和深浅比例偏差计罚分。
func (m *matrix) penalty() int {
	score, dark := 0, 0
	for y, row := range m.dark {
		score += linePenalty(row)
		var column [size]bool
		for x, cell := range row {
			column[x] = m.dark[x][y]
			if cell {
				dark++
			}
			if x > 0 && y > 0 && row[x-1] == cell && m.dark[y-1][x] == cell && m.dark[y-1][x-1] == cell {
				score += 3
			}
		}
		score += linePenalty(column)
	}

	// 每偏离 50% 整五个百分点加 10 分。
	deviation := dark*20 - size*size*10
	return score + max(deviation, -deviation)/(size*size)*10
}

func linePenalty(line [size]bool) int {
	score, run, window := 0, 0, 0
	for i, cell := range line {
		if i == 0 || line[i-1] != cell {
			run = 0
		}
		run++
		if run == 5 {
			score += 3
		} else if run > 5 {
			score++
		}

		// 匹配 1:1:3:1:1 深浅相间的图样及任一侧的四个浅色模块。
		window = (window << 1) & 0x7ff
		if cell {
			window |= 1
		}
		if i >= 10 && (window == 0b10111010000 || window == 0b00001011101) {
			score += 40
		}
	}
	return score
}
