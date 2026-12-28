// Package exception 统一管理发给用户的失败提示，避免在聊天中暴露内部错误和凭证。
package exception

// 命令的会话限制、平台能力和配置冲突提示。
const (
	ChatRequired      = "请在私聊或群聊中使用。"
	LoginPrivate      = "请私聊机器人使用解析器登录。"
	LogoutPrivate     = "请私聊机器人使用解析器退出。"
	LoginUnsupported  = "该平台暂不支持登录。"
	LogoutUnsupported = "该平台暂不支持退出。"
	ConfigConflict    = "配置已变更或有待应用的修改，请检查配置后重试。"
)

// CredentialSyncFailed 提醒管理员凭证已清除，仅配置文件同步失败。
func CredentialSyncFailed(platform string) string {
	return "已清除 " + platform + " 客户端凭证，但配置文件同步失败。"
}

// CredentialMissing 提示指定平台没有可清除的凭证。
func CredentialMissing(platform string) string {
	return "尚未填写 " + platform + " 客户端凭证。"
}
