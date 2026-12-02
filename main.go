package main

import (
	"log/slog"
	"os"

	"github.com/AlonaBot/AlonaBot/sdk"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/bot"
)

func New() *sdk.Plugin {
	plugin := sdk.NewPlugin()
	bot.Register(plugin)
	return plugin
}

func main() {
	if err := sdk.Run(New()); err != nil {
		slog.Error("Video parser plugin stopped", "error", err)
		os.Exit(1)
	}
}
