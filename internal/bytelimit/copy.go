// Package bytelimit 限制流式写入的字节数，统一标识响应和本地文件超限。
package bytelimit

import (
	"errors"
	"io"
)

// ErrTooLarge 表示内容超出调用方指定的字节上限。
var ErrTooLarge = errors.New("response exceeds the configured size limit")

// Copy 最多写入 limit 字节，额外读取一个字节以区分刚好写满和内容超限。
func Copy(dst io.Writer, src io.Reader, limit int64) error {
	n, err := io.Copy(dst, io.LimitReader(src, limit))
	if err != nil || n < limit {
		return err
	}
	var extra [1]byte
	if _, err := io.ReadFull(src, extra[:]); err == io.EOF {
		return nil
	} else if err != nil {
		return err
	}
	return ErrTooLarge
}
