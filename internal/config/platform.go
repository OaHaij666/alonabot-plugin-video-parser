package config

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/network"
	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/video"
)

// platformOptions 在同一快照内解析引用。新旧配置不能为同一平台指定不同出口或混用两组服务。
func (v Config) platformOptions() (map[string]video.Options, error) {
	routes, bindings, err := v.routes()
	if err != nil {
		return nil, err
	}
	all := make(map[string]video.Options)
	for platform, name := range bindings {
		all[platform] = video.Options{Network: routes[name]}
	}
	if !v.HeyboxDisableBrowser && !validBrowserPath(v.HeyboxBrowserPath) {
		return nil, fmt.Errorf("heybox_browser_path：请填写浏览器绝对路径或留空")
	}
	hey := all["heybox"]
	hey.DisableBrowser, hey.BrowserPath = v.HeyboxDisableBrowser, v.HeyboxBrowserPath
	all["heybox"] = hey

	// 旧版按首行确定网络和浏览器；回退关闭时，首行留空也不能启用后续服务。
	seen, legacyServices := map[string]bool{}, map[string]bool{}
	for i, row := range v.Parsers {
		id := row.Key()
		var fields struct{ Route, Endpoint, Token string }
		if err := row.Bind(&fields); err != nil {
			return nil, err
		}
		route, err := routes.lookup(fields.Route)
		if err != nil {
			return nil, fmt.Errorf("旧版解析器第 %d 行 route：%w", i+1, err)
		}
		if fields.Endpoint != "" {
			if !validEndpoint(fields.Endpoint) {
				return nil, fmt.Errorf("旧版解析器第 %d 行 endpoint：请填写公网 HTTPS 地址", i+1)
			}
			legacyServices[id] = true
		}
		opts := all[id]
		if !seen[id] {
			if name := bindings[id]; name == "" {
				opts.Network = route
			} else if fields.Route != "" && fields.Route != directRoute && fields.Route != name {
				return nil, fmt.Errorf("旧版解析器第 %d 行 route：与网络模板绑定冲突", i+1)
			}
			if id == "heybox" {
				path, disabled := row.String("browser_path"), row.Bool("disable_browser")
				if !disabled && !validBrowserPath(path) {
					return nil, fmt.Errorf("旧版解析器第 %d 行 browser_path：请填写浏览器绝对路径或留空", i+1)
				}
				if path != "" || disabled {
					if opts.BrowserPath != "" || opts.DisableBrowser {
						return nil, fmt.Errorf("旧版解析器第 %d 行：请勿同时配置两处小黑盒浏览器设置", i+1)
					}
					opts.BrowserPath, opts.DisableBrowser = path, disabled
				}
			}
		}
		if !seen[id] || v.ResolverFallback {
			addService(&opts, fields.Endpoint, fields.Token, v.ResolverFallback)
		}
		seen[id] = true
		all[id] = opts
	}

	// 服务只携带本行令牌，不能改变平台网络或浏览器设置。
	for i, row := range v.Resolvers {
		var fields struct {
			Platforms       []string
			Endpoint, Token string
		}
		if err := row.Bind(&fields); err != nil {
			return nil, err
		}
		if !validEndpoint(fields.Endpoint) {
			return nil, fmt.Errorf("外部解析服务第 %d 行 endpoint：请填写公网 HTTPS 地址", i+1)
		}
		for _, id := range fields.Platforms {
			if legacyServices[id] {
				return nil, fmt.Errorf("外部解析服务第 %d 行 platforms：请先移除 %s 的旧版服务地址", i+1, id)
			}
			opts := all[id]
			addService(&opts, fields.Endpoint, fields.Token, v.ResolverFallback)
			all[id] = opts
		}
	}
	return all, nil
}

func validBrowserPath(path string) bool {
	return path == "" || (filepath.IsAbs(path) && !strings.ContainsRune(path, 0))
}

// validEndpoint 只校验静态地址，实际请求仍由网络层校验 DNS 结果。
func validEndpoint(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || network.CheckURL(u) != nil || strings.HasSuffix(u.Host, ":") {
		return false
	}
	host := strings.TrimSuffix(u.Hostname(), ".")
	return strings.ContainsAny(host, ".:")
}

func addService(opts *video.Options, endpoint, token string, fallback bool) {
	if endpoint == "" {
		return
	}
	if opts.Endpoint == "" {
		opts.Endpoint, opts.Token = endpoint, token
		return
	}
	if fallback && len(opts.Backups) < video.MaxResolvers-1 {
		opts.Backups = append(opts.Backups, video.Resolver{Endpoint: endpoint, Token: token})
	}
}
