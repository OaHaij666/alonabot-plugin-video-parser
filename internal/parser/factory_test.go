package parser

import (
	"errors"
	"strings"
	"testing"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

func TestFactory(t *testing.T) {
	f, other := NewFactory(), NewFactory()
	all := f.Parsers()
	ids := strings.Fields("bilibili acfun douyin kuaishou qzone channels weibo xhs heybox zhihu tiktok youtube instagram twitter")
	if len(all) != len(ids) {
		t.Fatalf("registered %d platforms", len(all))
	}
	for i, id := range ids {
		p, err := f.GetByName(id)
		if err != nil || p != all[i] || p.Name() != id {
			t.Fatalf("lookup %s: %v", id, err)
		}
		if second, _ := other.GetByName(id); second == p {
			t.Fatalf("shared %s across plugins", id)
		}
	}
	all[0] = nil
	p, item, err := f.GetByURL("https://b23.tv/example")
	if err != nil || item.Platform != "bilibili" {
		t.Fatalf("short link: %v", err)
	}
	for _, name := range []string{"B站", "哔哩哔哩", "BiliBili"} {
		if got, err := f.GetByName(name); err != nil || got != p {
			t.Fatalf("lookup %s: %v", name, err)
		}
	}
	if _, err := f.GetByName("unknown"); err == nil {
		t.Fatal("accepted unknown platform")
	}
	if _, _, err := f.GetByURL("https://b23.tv.example.org/example"); err == nil {
		t.Fatal("accepted unrelated host")
	}
	item.Platform = "douyin"
	if _, err := p.Parse(t.Context(), item, t.TempDir(), video.Options{}); !errors.Is(err, video.ErrUnavailable) {
		t.Fatalf("mismatched parser: %v", err)
	}
}

func TestCredentialCapability(t *testing.T) {
	for _, p := range NewFactory().Parsers() {
		managed, ok := p.(CredentialParser)
		if ok != (p.Name() == "bilibili") {
			t.Fatalf("unexpected credential support for %s", p.Name())
		}
		if !ok {
			continue
		}
		const raw = `{"access_token":"fixture"}`
		if managed.ValidateCredential("") != nil || managed.ValidateCredential(raw) != nil {
			t.Fatal("expected clear and user token to be accepted")
		}
		for _, bad := range []string{`{`, `{"client_secret":"fixture"}`, `{"access_token":"  "}`, `{"access_token":42}`} {
			if err := managed.ValidateCredential(bad); err == nil || strings.Contains(err.Error(), "fixture") {
				t.Fatal("invalid credential accepted or echoed")
			}
		}
		if managed.CredentialStatus("") != "未填写" || managed.CredentialStatus(raw) != "已填写，登录状态未验证" {
			t.Fatal("unexpected credential status")
		}
	}
}
