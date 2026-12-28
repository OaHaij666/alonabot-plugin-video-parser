package delivery

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

// Summary 仅拼接可展示的作品信息，不读取来源 URL。返回空串时调用方应跳过摘要。
func Summary(info video.Info) string {
	var fields []string
	if title := summaryText(info.Title); title != "" {
		fields = append(fields, "标题："+title)
	}
	if author := summaryText(info.Author); author != "" {
		fields = append(fields, "作者："+author)
	}
	if info.Duration > 0 {
		fields = append(fields, "时长："+summaryDuration(info.Duration))
	}
	return strings.Join(fields, " · ")
}

// 标题和作者也可能被上游填成直链。整项省略，避免只删除网址前缀后留下签名或临时路径。
var linkOrParameter = regexp.MustCompile(`(?i)https?:|[/\\]{2}|[\pL\pN-]+\.[a-z]{2,}|%[0-9a-f]{2}|&#|&(?:sol|colon|equals);|=|\.(?:mp4|m4a|m3u8|m4s)\b`)

func summaryText(raw string) string {
	clean := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.IsSpace(r) {
			return ' '
		}
		return r
	}, raw)
	words := strings.Fields(clean)
	// 在截断之前检查，空白和不可见字符不能拆开地址或参数名来绕过判断。
	if linkOrParameter.MatchString(strings.Join(words, "")) {
		return ""
	}
	return video.CleanMetadata(strings.Join(words, " "))
}

func summaryDuration(d time.Duration) string {
	seconds := int64(d / time.Second)
	switch {
	case seconds == 0:
		return "不足1秒"
	case seconds < 60:
		return fmt.Sprintf("%d秒", seconds)
	case seconds < 3600:
		return fmt.Sprintf("%d分%d秒", seconds/60, seconds%60)
	default:
		return fmt.Sprintf("%d小时%d分%d秒", seconds/3600, seconds/60%60, seconds%60)
	}
}
