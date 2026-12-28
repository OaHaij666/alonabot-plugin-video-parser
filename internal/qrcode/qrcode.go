// Package qrcode 将短字符串编码为 PNG 二维码。
//
// 只支持 ISO/IEC 18004 的版本 9、L 级纠错和字节模式，不解析输入，也不访问网络。
package qrcode

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
)

const (
	version = 9
	size    = 17 + 4*version
	quiet   = 4 // 四周留白的模块数。
	scale   = 6 // 每个模块的像素边长。

	// 版本 9-L 由两个等长纠错块构成，没有余位。
	blockCount = 2
	blockData  = 116
	blockECC   = 30
	dataWords  = blockCount * blockData
	totalWords = blockCount * (blockData + blockECC)
	maxBytes   = dataWords - 2 // 模式、长度及终止符共占两字节。
)

// PNG 将 text 的原始字节编码为带四模块留白的版本 9-L 二维码 PNG。
// text 超过 230 字节时返回错误；不转码，也不写入字符集标识。
func PNG(text string) ([]byte, error) {
	if len(text) > maxBytes {
		return nil, fmt.Errorf("QR text exceeds %d bytes", maxBytes)
	}

	// 1. 生成数据码字和纠错码字，按块间交织后的顺序装入矩阵。
	words := interleave(dataCodewords(text))
	var base matrix
	base.drawFunctions()
	base.placeCodewords(words)

	// 2. 按模块分布选出罚分最低的掩模。
	m := base.bestMask()

	// 3. 将矩阵连同留白绘制成黑白 PNG。
	const pixels = (size + 2*quiet) * scale
	img := image.NewPaletted(image.Rect(0, 0, pixels, pixels), color.Palette{color.White, color.Black})
	for y, row := range m.dark {
		for x, dark := range row {
			if !dark {
				continue
			}
			left := (x + quiet) * scale
			top := (y + quiet) * scale
			for dy := range scale {
				offset := (top+dy)*img.Stride + left
				for dx := range scale {
					img.Pix[offset+dx] = 1
				}
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, fmt.Errorf("encode QR PNG: %w", err)
	}
	return buf.Bytes(), nil
}

// dataCodewords 要求 text 已通过字节数上限检查。
func dataCodewords(text string) [dataWords]byte {
	var data [dataWords]byte

	// 版本 9 的字节模式以 4 位模式和 8 位长度起始，因此载荷与码字错开半字节。
	data[0] = 0x40 | byte(len(text)>>4)
	high := byte(len(text) << 4)
	for i := range len(text) {
		data[i+1] = high | text[i]>>4
		high = text[i] << 4
	}
	data[len(text)+1] = high // 低半字节是四个终止位。

	for i, pad := len(text)+2, byte(0xec); i < len(data); i++ {
		data[i] = pad
		pad ^= 0xec ^ 0x11
	}
	return data
}

// interleave 按列交织两个等长块，先放数据码字，再放纠错码字。
func interleave(data [dataWords]byte) [totalWords]byte {
	var words [totalWords]byte
	divisor := eccDivisor()
	for block := range blockCount {
		part := data[block*blockData : (block+1)*blockData]
		for i, value := range part {
			words[i*blockCount+block] = value
		}
		for i, value := range eccRemainder(part, divisor) {
			words[dataWords+i*blockCount+block] = value
		}
	}
	return words
}

// eccDivisor 返回 QR Reed-Solomon 生成多项式的系数，省略首项的 1。
func eccDivisor() [blockECC]byte {
	var divisor [blockECC]byte
	divisor[blockECC-1] = 1

	// 依次乘以 (x + αⁱ)，其中 α = 2。
	for i, root := 0, byte(1); i < blockECC; i++ {
		for j := range divisor {
			divisor[j] = gfMultiply(divisor[j], root)
			if j+1 < blockECC {
				divisor[j] ^= divisor[j+1]
			}
		}
		root = gfMultiply(root, 2)
	}
	return divisor
}

// eccRemainder 返回数据多项式乘以 x 的 30 次方后除以 divisor 的余数。
func eccRemainder(data []byte, divisor [blockECC]byte) [blockECC]byte {
	var remainder [blockECC]byte
	for _, value := range data {
		factor := value ^ remainder[0]
		copy(remainder[:], remainder[1:])
		remainder[blockECC-1] = 0
		for i, coeff := range divisor {
			remainder[i] ^= gfMultiply(coeff, factor)
		}
	}
	return remainder
}

// gfMultiply 在 QR 指定的有限域 GF(256) 中相乘，约简多项式为 0x11d。
func gfMultiply(x, y byte) byte {
	var product byte
	for y != 0 {
		if y&1 != 0 {
			product ^= x
		}
		carry := x & 0x80
		x <<= 1
		if carry != 0 {
			x ^= 0x1d
		}
		y >>= 1
	}
	return product
}
