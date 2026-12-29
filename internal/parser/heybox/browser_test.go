package heybox

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

func TestFindBrowser(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	name := "chromium"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	auto := filepath.Join(dir, name)
	manual := filepath.Join(dir, "custom browser.exe")
	for _, path := range []string{auto, manual} {
		if err := os.WriteFile(path, nil, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for path, want := range map[string]string{"": auto, manual: manual} {
		if got, err := findBrowser(path); err != nil || got != want {
			t.Errorf("findBrowser(%q) = %q, %v; want %q", path, got, err, want)
		}
	}
	for _, path := range []string{name, dir, filepath.Join(dir, "missing.exe")} {
		if _, err := findBrowser(path); !errors.Is(err, video.ErrHelper) {
			t.Errorf("findBrowser(%q) = %v; want ErrHelper", path, err)
		}
	}
}

func TestDOMOutputCancelsOnOverflow(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	out := &domOutput{stop: cancel}
	if _, err := out.Write(make([]byte, maxDOMBytes)); err != nil || ctx.Err() != nil {
		t.Fatal("rejected exact limit")
	}
	if _, err := out.Write([]byte("x")); !errors.Is(err, video.ErrFormat) || ctx.Err() == nil || !out.overflow {
		t.Fatal("oversized DOM did not stop rendering")
	}
}
