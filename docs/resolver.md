# HTTPS 解析服务

在插件配置的 `parsers` 中添加对应平台模板，填写 `endpoint` 和可选的 `token`。默认只使用同平台第一条配置，后续条目保留原顺序。`endpoint` 使用公网 HTTPS 地址。配置 `token` 后，请求携带 Bearer 鉴权。

插件向 `endpoint` 发送 JSON POST 请求。

```json
{
  "platform": "bilibili",
  "url": "https://www.bilibili.com/video/BV1GJ411x7h7"
}
```

成功时返回 HTTP 200 和 JSON。

```json
{
  "title": "视频标题",
  "author": "作者",
  "video_url": "https://media.example.org/clip.mp4",
  "duration_seconds": 12
}
```

`video_url` 为必填项，指向可直接下载的 H.264 MP4。若有音轨，音频须为 AAC。插件下载媒体时校验目标地址、实际文件大小、编码和时长。Bearer 令牌仅用于请求解析服务。

## 可选的服务回退

全局启用 `resolver_fallback` 后，按同平台条目顺序使用前 3 个非空地址。每个地址仅使用自己行的令牌，网络策略仍以首行为准。B 站动态和短链先定位原稿件，外部服务只收到规范化后的稿件链接，不接收 B 站登录态。其他分享链接可能保留原始分享参数。禁止携带鉴权跟随跳转，媒体请求不带服务令牌。

多服务模式下，单个服务的解析与取件合计最多 8 秒，按剩余任务时间为后续服务及原生解析留出份额。连接、响应、媒体取件或格式失败后尝试下一项；成功、大小或时长超限、任务取消及本机工具缺失时停止。所有服务未取得可用媒体时转入原生策略。失败服务的标题、作者、时长不会带到下一项。
