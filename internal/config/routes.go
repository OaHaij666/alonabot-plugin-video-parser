package config

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/AlonaBot/AlonaBot/sdk"
	"github.com/AlonaBot/AlonaBot/sdk/options"

	"github.com/OaHaij666/alonabot-plugin-video-parser/internal/network"
)

const (
	directRoute = "direct"
	directLabel = "直连（系统 DNS）"
)

type routeTable map[string]network.Options

// routes 只解析当前配置快照，不在插件实例间缓存代理凭证。
func (v Config) routes() (routeTable, map[string]string, error) {
	routes := routeTable{directRoute: {DNS: "system"}}
	bindings := make(map[string]string)
	for i, row := range v.Networks {
		var fields struct {
			Name, Proxy string
			Platforms   []string
			DNS         string `config:"dns"`
		}
		if err := row.Bind(&fields); err != nil {
			return nil, nil, err
		}
		if fields.Name == "" || strings.TrimSpace(fields.Name) != fields.Name {
			return nil, nil, fmt.Errorf("第 %d 个网络模板名称为空或含首尾空白", i+1)
		}
		if _, exists := routes[fields.Name]; exists || fields.Name == directLabel {
			return nil, nil, fmt.Errorf("第 %d 个网络模板名称重复或已保留", i+1)
		}
		if err := network.CheckProxy(fields.Proxy); err != nil {
			return nil, nil, fmt.Errorf("网络模板第 %d 行 proxy：请填写有效的 HTTP/HTTPS 代理地址", i+1)
		}
		for _, id := range fields.Platforms {
			if _, exists := bindings[id]; exists {
				return nil, nil, fmt.Errorf("网络模板第 %d 行 platforms：%s 已绑定网络策略", i+1, id)
			}
			bindings[id] = fields.Name
		}
		routes[fields.Name] = network.Options{Proxy: fields.Proxy, DNS: fields.DNS}
	}
	return routes, bindings, nil
}

// lookup 仅在未指定路线时使用默认出口，不替换失效的引用。
func (routes routeTable) lookup(name string) (network.Options, error) {
	if name == "" {
		name = directRoute
	}
	route, ok := routes[name]
	if !ok {
		return network.Options{}, fmt.Errorf("网络模板 %q 不存在", name)
	}
	return route, nil
}

// registerRoutes 只向配置面板提供已保存的模板名称，不返回代理地址。
func registerRoutes(p *sdk.Plugin) {
	p.ConfigOptions("routes", func(_ context.Context, q options.Query) (options.Page, error) {
		var cfg Config
		if err := p.Config().Bind(&cfg); err != nil {
			return options.Page{}, err
		}
		routes, _, err := cfg.routes()
		if err != nil {
			return options.Page{}, err
		}
		return routes.page(q), nil
	})
}

// page 回显已保存的值时忽略搜索词，普通搜索始终把内置直连排在最前。
func (routes routeTable) page(q options.Query) options.Page {
	names := []string{directRoute}
	for name := range routes {
		if name != directRoute {
			names = append(names, name)
		}
	}
	slices.Sort(names[1:])
	page := options.Page{Options: []options.Option{}}
	for _, name := range names {
		label := name
		if name == directRoute {
			label = directLabel
		}
		if len(q.Values) > 0 {
			if !slices.Contains(q.Values, name) {
				continue
			}
		} else if !strings.Contains(strings.ToLower(label), strings.ToLower(q.Search)) {
			continue
		}
		if q.Limit > 0 && len(page.Options) >= q.Limit {
			page.More = true
			break
		}
		page.Options = append(page.Options, options.Option{Value: name, Label: label})
	}
	return page
}
