# HTTPS 解析服务

在插件配置的 `parsers` 中添加对应平台模板，填写 `endpoint` 和可选的 `token`。同一平台使用第一条配置，后续条目保留原顺序。`endpoint` 使用公网 HTTPS 地址。配置 `token` 后，请求携带 Bearer 鉴权。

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
