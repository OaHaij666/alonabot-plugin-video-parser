// Package bot connects video parsing to AlonaBot messages and commands.
package bot

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"
	"unicode"

	"github.com/AlonaBot/AlonaBot/sdk"
	"github.com/AlonaBot/AlonaBot/sdk/config"
	"github.com/AlonaBot/AlonaBot/sdk/errcode"
	"github.com/AlonaBot/AlonaBot/sdk/media"
	"github.com/AlonaBot/AlonaBot/sdk/message"
	"github.com/AlonaBot/AlonaBot/sdk/rule"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/link"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/safehttp"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

// Register adds video commands and automatic link detection to the plugin.
func Register(plugin *sdk.Plugin) {
	p := &parser{fetch: video.New().Fetch}
	plugin.Command("解析").Alias("parsevideo").Args("link").Optional("link").RawTail().
		Description("Download and send a supported public video").UsageKey("parse.usage").Handle(p.command)
	plugin.OnMessage().ID("parse.detect").Priority(-5).Rule(rule.NotCommand()).Handle(p.detect)
}

type parser struct {
	fetch func(context.Context, link.Link, string, video.Options) (video.File, error)
	jobs  jobGate
}

type eventHandler interface {
	Reply(string, ...message.Segment) error
	T(string, ...any) string
	Continue(func(*sdk.ContinuationContext) error) error
	StopPropagation()
}

func (p *parser) command(c *sdk.CommandContext, text string) error {
	e := c.Event()
	if !chatAllowed(e) {
		return c.Reply(c.T("parse.chat"))
	}
	item, ok := link.Find(text)
	if !ok {
		if payload, ok := e.Payload.(*message.CreatedPayload); ok {
			item, _ = cardLink(payload.Chain)
		}
		if item.URL == nil {
			return c.Reply(c.T("parse.usage"))
		}
	}
	return p.schedule(c, item, true)
}

func (p *parser) detect(c *sdk.MessageContext, payload *message.CreatedPayload) error {
	e := c.Event()
	if !chatAllowed(e) {
		return nil
	}
	if e.ChatType == message.ChatGroup && !groupTrigger(payload.Chain, e.AccountID, c.Config().Bool("auto_group")) {
		return nil
	}
	for _, segment := range payload.Chain {
		switch segment.(type) {
		case message.VideoSegment, message.FileSegment, message.ForwardSegment:
			return nil
		}
	}
	item, ok := messageLink(payload.Chain)
	if !ok {
		return nil
	}
	return p.schedule(c, item, false)
}

func chatAllowed(e *message.Event) bool {
	return e != nil && e.Session != "" && e.Actor != nil &&
		e.Actor.ExternalUserID != "" && e.Actor.ExternalUserID != e.AccountID &&
		(e.ChatType == message.ChatPrivate || e.ChatType == message.ChatGroup)
}

func groupTrigger(chain message.Chain, account string, autoGroup bool) bool {
	for _, segment := range chain {
		if mention, ok := segment.(message.MentionSegment); ok {
			if account != "" && mention.ExternalUserID == account {
				return true
			}
			autoGroup = false
		}
	}
	return autoGroup
}

func (p *parser) schedule(c eventHandler, item link.Link, explicit bool) error {
	if !item.CanResolve() {
		if explicit {
			return c.Reply(c.T("parse.platform_pending"))
		}
		return nil
	}
	err := c.Continue(func(next *sdk.ContinuationContext) error {
		return p.process(next, item, explicit)
	})
	if err != nil {
		if errcode.Of(err) == errcode.ResourceExhausted {
			if explicit {
				return c.Reply(c.T("parse.busy"))
			}
			return nil
		}
		return err
	}
	if explicit {
		c.StopPropagation()
	}
	return nil
}

func (p *parser) process(c *sdk.ContinuationContext, item link.Link, explicit bool) error {
	// Mixed-media posts (image articles, photo notes) stay silent when they
	// turn out to have no playable video; a URL that is certainly a video
	// always reports the failure so the sender knows the request was seen.
	fail := func(key string) error {
		if c.Err() != nil || (!explicit && !item.DefiniteVideo()) {
			return nil
		}
		return c.Reply(c.T(key))
	}
	cfg := c.Config()
	key := jobKey{c.Instance(), c.Session(), item.Key()}
	window := time.Duration(cfg.Int("dedup_seconds")) * time.Second
	result := p.jobs.start(key, int(cfg.Int("max_concurrent")), time.Now())
	if result != jobStarted {
		if result == jobDuplicate {
			return fail("parse.duplicate")
		}
		return fail("parse.busy")
	}
	var cooldown time.Duration
	defer func() { p.jobs.finish(key, cooldown) }()

	dir, err := os.MkdirTemp("", "alonabot-video-")
	if err != nil {
		return fail("parse.storage")
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			c.Logger().Warn("Failed to clean temporary video files")
		}
	}()

	ctx, cancel := context.WithTimeout(c.Context(), time.Duration(cfg.Int("timeout_seconds"))*time.Second)
	defer cancel()
	file, err := p.fetch(ctx, item, dir, options(cfg, item.Platform))
	if err != nil {
		return fail(fetchFailure(ctx, err))
	}

	f, err := os.Open(file.Path)
	if err != nil {
		return fail("parse.storage")
	}
	defer f.Close()
	ref, err := media.Upload(ctx, f, "video/mp4")
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return fail("parse.timeout")
		}
		return fail("parse.upload")
	}

	deliverFile := cfg.String("delivery") == "file"
	var detail string
	if explicit {
		detail = description(c, file.Info)
	}
	var segment message.Segment = message.VideoSegment{
		Source: ref.Source(), Duration: file.Info.Duration, Caption: detail,
	}
	if deliverFile {
		segment = message.FileSegment{Source: ref.Source(), Filename: "video.mp4", MIME: "video/mp4"}
	}
	status, err := segmentSupported(c, segment)
	if err != nil || status == message.SupportUnsupported {
		return fail("parse.unsupported")
	}
	if ctx.Err() != nil {
		return fail("parse.timeout")
	}
	receipt, err := c.Send(segment)
	switch videoStatus(receipt) {
	case message.PartAccepted:
		cooldown = window
		if deliverFile && detail != "" {
			return c.Reply(detail)
		}
		return nil
	case message.PartUnknown:
		cooldown = window
		return fail("parse.unknown")
	}
	if err == nil && receipt == nil {
		cooldown = window
		return fail("parse.unknown")
	}
	return fail("parse.send")
}

// segmentSupported reports whether the target chat accepts the segment's
// standard format, replacing the removed CheckMessage preflight.
func segmentSupported(c conversationChecker, segment message.Segment) (message.SupportStatus, error) {
	desc, err := c.GetMessageFormats(c.Session())
	if err != nil {
		return message.SupportUnknown, err
	}
	var name string
	switch segment.(type) {
	case message.VideoSegment:
		name = message.StandardVideo.Key().Name
	case message.FileSegment:
		name = message.StandardFile.Key().Name
	default:
		return message.SupportSupported, nil
	}
	for _, format := range desc.Formats {
		if format.Name == name && format.Version == 1 {
			return format.Status, nil
		}
	}
	return message.SupportUnknown, nil
}

type conversationChecker interface {
	GetMessageFormats(sid string) (*message.OutboundDescription, error)
	Session() string
}

func options(cfg config.Values, platform string) video.Options {	opts := video.Options{
		Limits: video.Limits{
			Bytes:    cfg.Int("max_size_mib") << 20,
			Duration: time.Duration(cfg.Int("max_duration_seconds")) * time.Second,
		},
		Proxy:        cfg.String("proxy"),
		DNSOverHTTPS: cfg.String("dns_over_https"),
	}
	for _, overrides := range cfg.Objects("platforms") {
		if overrides.String("platform") == platform {
			opts.Endpoint = overrides.String("endpoint")
			opts.Token = overrides.String("token")
			break
		}
	}
	return opts
}

func fetchFailure(ctx context.Context, err error) string {
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return "parse.timeout"
	case errors.Is(err, safehttp.ErrTooLarge):
		return "parse.size"
	case errors.Is(err, video.ErrDuration):
		return "parse.duration"
	case errors.Is(err, video.ErrFormat):
		return "parse.format"
	case errors.Is(err, video.ErrHelper):
		return "parse.helper"
	case errors.Is(err, video.ErrBackend):
		return "parse.backend"
	default:
		return "parse.unavailable"
	}
}

func videoStatus(receipt *message.SendResult) message.PartStatus {
	if receipt == nil {
		return message.PartNotAttempted
	}
	if receipt.Status == message.SendAccepted {
		return message.PartAccepted
	}
	// OneBot sends the video before its caption. Both operations may map to the same index.
	for _, part := range receipt.PartResults {
		for _, index := range part.SegmentIndexes {
			if index == 0 {
				return part.Status
			}
		}
	}
	if receipt.Status == message.SendUnknown {
		return message.PartUnknown
	}
	return message.PartRejected
}

type translator interface {
	T(string, ...any) string
}

func description(c translator, info video.Info) string {
	var lines []string
	if title := compact(info.Title, 160); title != "" && !hasParseLink(title) {
		lines = append(lines, title)
	}
	if author := compact(info.Author, 80); author != "" && !hasParseLink(author) {
		lines = append(lines, c.T("parse.author", "author", author))
	}
	if info.Duration > 0 {
		lines = append(lines, c.T("parse.length", "duration", info.Duration.Round(time.Second)))
	}
	return strings.Join(lines, "\n")
}

func compact(text string, limit int) string {
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf) {
			return ' '
		}
		return r
	}, text)
	runes := []rune(strings.Join(strings.Fields(text), " "))
	if len(runes) > limit {
		return string(runes[:limit]) + "…"
	}
	return string(runes)
}

func hasParseLink(text string) bool {
	_, ok := link.Find(text)
	return ok
}
