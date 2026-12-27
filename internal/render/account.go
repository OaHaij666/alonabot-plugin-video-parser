package render

// AccountStatus 将平台展示名和填写状态组合为一行。
func AccountStatus(name, status string) string { return name + "：" + status + "。" }
