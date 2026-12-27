# 验证说明

## 本地验证

使用 Go 1.27.5。`go.mod` 已固定到 [AlonaBot #566](https://github.com/AlonaBot/AlonaBot/pull/566) 的 SDK 修订 `51df12d5ef87`，可独立构建。请将配套的 `alonabot` 加入 `PATH`，在插件根目录执行以下命令。

```fish
go vet ./...
go test -race ./...
alonabot check .
```

## 旧版公开样例记录

环境为 AlonaBot Core 0.5.0、官方 OneBot 11 适配器 0.4.0、Go 1.27.1 和 yt-dlp 2026.11.23。样例结果记录于 2026-12-02。媒体已下载的结果均以 ffprobe 校验为准。

| 平台 | 实际结果 |
| --- | --- |
| B 站 | 已用 `BV1GJ411x7h7` 完整下载并校验 MP4。验证直连和代理。 |
| AcFun | 已用 `ac35457073` 完整下载和合并 HLS，并校验 MP4。验证直连和代理。 |
| 抖音 | 空配置通过移动分享页和临时访客会话下载 46.5 秒 MP4。[公开样例](https://v.douyin.com/-_FktT-7sCk/) |
| 快手 | 已用 `JT195ZHT` 完整下载并校验 MP4。样例为 112,233,102 字节，使用 120 MiB 测试限额。 |
| QQ 空间 | 已完整下载普通视频动态和图文动态内的视频，分别约 12.1 MB 和 1.94 MB。 |
| 微信视频号 | 仅保留链接识别入口。 |
| 微博 | 已用移动端博文 `4189191225395228` 取得并校验 MP4。 |
| 小红书 | 已匿名下载并校验笔记 `69ce30d3000000002100791c` 的 35.78 秒 MP4。部分样例只返回标题或登录页。[样例来源](https://github.com/yt-dlp/yt-dlp/issues/16519) |
| 小黑盒 | 仅保留链接识别入口。 |
| 知乎 | 已用独立视频 `1342930761977176064` 下载并校验 MP4。专栏、回答、想法走公开页面视频来源提取。 |
| TikTok | 已用 `6984138651336838402` 经插件下载并校验 18.67 秒 MP4。复测时 `https://dns.google/resolve` 未取得媒体，改用 `https://8.8.8.8/resolve` 后通过。 |
| YouTube | `jNQXAC9IVRw` 完整下载并校验为 19 秒 MP4。较长样例曾遇到音轨取件超时。 |
| Instagram | 已校验三条视频样例。其中一条源站仅提供静音视频，插件保留静音。 |
| X / Twitter | 已校验状态 `719944021058060289` 的视频。 |

## 授权解析服务

使用合成 MP4 回归测试抖音和小红书的解析服务接入。测试覆盖请求鉴权、媒体取件、文件大小上限和 MP4 校验。解析服务的 Bearer 令牌不会发送给媒体服务器。

## 隔离 OneBot 端到端测试

测试以临时数据目录启动配套 Core、官方适配器和插件包。使用本地合成 MP4 和模拟 WebSocket 协议端，不需要 QQ 账号。覆盖管理员命令、会话开关、插件重启、链接去重、托管媒体取件、拒收重试和时长限制。收到的媒体与原始 MP4 做逐字节比对。

```fish
uv run tests/integration/core_onebot.py \
  --core /path/to/alonabot \
  --adapter /path/to/adapter.tar.gz \
  --plugin /path/to/plugin.tar.gz \
  --tools-dir /path/to/ffmpeg-tools
```

运行脚本需要 Python 3.11、websockets 15 和支持 libx264 的 FFmpeg。可选的站点测试接收 `VIDEO_TEST_PUBLIC_URL`、`VIDEO_TEST_PROXY`、`VIDEO_TEST_DOH` 和 `VIDEO_TEST_MAX_MIB`。

```fish
env VIDEO_TEST_PUBLIC_URL=https://www.bilibili.com/video/BV1GJ411x7h7 \
  go test ./tests/live -run '^TestPublicFixture$' -v
```
