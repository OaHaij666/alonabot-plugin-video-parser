package account

import (
	"testing"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/parser"
)

func TestAccountSelection(t *testing.T) {
	p := handler{factory: parser.NewFactory()}
	if got := p.accountStatus(nil); got != "B 站：未填写。" {
		t.Fatalf("可管理平台列表异常 %q", got)
	}
	if p.account("B 站") != p.account("bilibili") || p.account("抖音") != nil || p.account("youtube") != nil {
		t.Fatal("平台别名或凭证能力匹配错误")
	}
}
