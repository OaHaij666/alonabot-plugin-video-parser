package plugin

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/AlonaBot/AlonaBot/sdk/config"
)

func migrateConfig(_ context.Context, raw json.RawMessage) (json.RawMessage, error) {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	delete(doc, "auto_group")
	if old, ok := doc["platforms"]; ok {
		var platforms []map[string]json.RawMessage
		if err := json.Unmarshal(old, &platforms); err != nil {
			return nil, err
		}
		var entries []map[string]map[string]json.RawMessage
		if current, ok := doc["parsers"]; ok {
			if err := json.Unmarshal(current, &entries); err != nil {
				return nil, err
			}
		}
		for _, fields := range platforms {
			var name string
			if err := json.Unmarshal(fields["platform"], &name); err != nil {
				return nil, err
			}
			delete(fields, "platform")
			entries = append(entries, map[string]map[string]json.RawMessage{name: fields})
		}
		data, err := json.Marshal(entries)
		if err != nil {
			return nil, err
		}
		doc["parsers"] = data
		delete(doc, "platforms")
	}
	return json.Marshal(doc)
}

func (p *handler) checkParsers(cfg config.Config) error {
	seen := make(map[string]bool)
	for _, entry := range cfg.TemplateList("parsers") {
		account := p.account(entry.Key())
		if account == nil {
			continue
		}
		raw := entry.String("credential")
		if seen[entry.Key()] && raw != "" {
			return fmt.Errorf("请只在第一条 %s 配置中填写客户端凭证", account.DisplayName())
		}
		seen[entry.Key()] = true
		if err := account.ValidateCredential(raw); err != nil {
			return err
		}
	}
	return nil
}
