package render

const (
	// Timeout 提示任务已超时。
	Timeout = "视频处理超时。"
	// Duplicate 提示会话内重复请求。
	Duplicate = "该视频正在处理，或刚在这个会话里处理过。"
	// Busy 提示并发名额已满。
	Busy = "视频处理任务已满，请稍后重试。"
	// PrepareFailed 提示本地文件准备失败。
	PrepareFailed = "无法准备视频文件。"
	// UploadFailed 提示上传失败。
	UploadFailed = "无法将视频上传到 AlonaBot。"
	// Unsupported 提示会话缺少发送能力。
	Unsupported = "当前会话无法发送视频。"
	// Unconfirmed 提示投递结果未知。
	Unconfirmed = "未能确认视频是否已发出。"
	// Rejected 提示投递被拒收。
	Rejected = "聊天平台未接收该视频。"
)
