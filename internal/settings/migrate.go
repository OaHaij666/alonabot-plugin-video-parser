// Package settings 在 SDK 校验配置前迁移旧版插件设置。
package settings

import (
	"context"
	"encoding/json"
)

// Migrate 删除旧群聊开关，按原顺序把平台条目追加到已有解析器模板之后。
func Migrate(_ context.Context, raw json.RawMessage) (json.RawMessage, error) {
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
