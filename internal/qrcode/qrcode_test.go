package qrcode_test

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/qrcode"
)

const sampleURL = "http://example.test/qr?source="

func TestPNG(t *testing.T) {
	// 摘要由独立的 Python qrcode 生成：版本 9-L、字节模式，
	// 对包含实际格式信息的八种掩模评分后选最低分。按行以 0/1 记录每个模块。
	for _, tc := range []struct {
		name string
		text string
		want string
	}{
		{"short", sampleURL + "fixture", "9ec79767dd9b25863927f8c7c0d946cfd89df8fbc3305bc3db1632fe3ddd70d5"},
		{"capacity", sampleURL + strings.Repeat("x", 230-len(sampleURL)), "a12d1239e86e594714524c983aeef57c6bb73a1edde07714ed59016508eea1bf"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			encoded, err := qrcode.PNG(tc.text)
			if err != nil {
				t.Fatalf("PNG: %v", err)
			}
			img, err := png.Decode(bytes.NewReader(encoded))
			if err != nil {
				t.Fatalf("decode PNG: %v", err)
			}
			if got := matrixDigest(t, img); got != tc.want {
				t.Errorf("matrix digest = %s, want %s", got, tc.want)
			}
		})
	}
}

// matrixDigest 检查每个模块都是纯色、留白完整，并计算去除留白后的矩阵摘要。
func matrixDigest(t *testing.T, img image.Image) string {
	t.Helper()
	const (
		size  = 53
		quiet = 4
		span  = size + 2*quiet
	)
	bounds := img.Bounds()
	scale := bounds.Dx() / span
	if scale < 1 || bounds.Dx() != span*scale || bounds.Dy() != span*scale {
		t.Fatalf("image size = %v, want square with %d modules", bounds.Size(), span)
	}

	var modules []byte
	for y := range span {
		for x := range span {
			left, top := bounds.Min.X+x*scale, bounds.Min.Y+y*scale
			value, _, _, _ := img.At(left, top).RGBA()
			if value != 0 && value != 0xffff {
				t.Fatalf("module (%d, %d) is neither black nor white", x, y)
			}
			for dy := range scale {
				for dx := range scale {
					r, g, b, a := img.At(left+dx, top+dy).RGBA()
					if r != value || g != value || b != value || a != 0xffff {
						t.Fatalf("module (%d, %d) is not uniformly opaque black or white", x, y)
					}
				}
			}
			if x < quiet || y < quiet || x >= span-quiet || y >= span-quiet {
				if value != 0xffff {
					t.Fatalf("quiet zone contains a dark module at (%d, %d)", x, y)
				}
				continue
			}
			if value == 0 {
				modules = append(modules, 1)
			} else {
				modules = append(modules, 0)
			}
		}
	}
	return fmt.Sprintf("%x", sha256.Sum256(modules))
}

func TestPNGRejectsOverCapacity(t *testing.T) {
	// 其余字节为 ASCII，末尾的一个双字节字符使输入从 229 增至 231 字节。
	text := sampleURL + strings.Repeat("x", 229-len(sampleURL)) + "é"
	if encoded, err := qrcode.PNG(text); err == nil || encoded != nil {
		t.Fatalf("PNG: got %d bytes, error = %v; want nil and an error", len(encoded), err)
	}
}
