# 视频链接解析

解析公开视频链接并回发 MP4。支持 B 站、AcFun、抖音、快手、QQ 空间、微博、小红书、知乎、TikTok、YouTube、Instagram 和 X。微信视频号和小黑盒仅识别链接。

## 安装

在 AlonaBot Core 的 `PATH` 上安装 `yt-dlp`、`ffmpeg` 和 `ffprobe`，然后在 WebUI 上传并启用插件安装包。需要 AlonaBot Core 0.5.0 或更高版本。QQ 可使用官方 OneBot 11 适配器。

## 使用

发送 `/解析 <链接>`，也可使用 `/parsevideo <链接>`。私聊直接发送链接即可，群聊默认需 @ 机器人。支持从 QQ 分享卡片中读取链接。自动解析成功时只发送视频或文件。需要查看失败原因时，请使用解析命令。

## 配置

- 在会话 Profile 中开启 `auto_group`，即可在群聊中直接解析链接。
- 聊天平台无法播放视频消息时，可在插件配置或会话 Profile 中将 `delivery` 设为 `file`，发送 MP4 文件。默认发送视频消息。
- 插件配置页可调整文件大小、视频时长、超时、去重和并发上限，并设置网络代理。
- 可按平台配置 [HTTPS 解析服务](docs/resolver.md)。

[MIT](LICENSE)
