# TikTok 公开样例复测（2026-12-28）

[议题 #9](https://github.com/OaHaij666/alonabot-plugin-video-parser/issues/9) 尚未通过下载验收。以下是可追溯的历史链接，**不是已验证可播放的样例**。不能根据 HTTP 200、嵌入信息或提取失败断言作品仍然公开、已删除或需要登录。

Linux、yt-dlp 2026.11.23。隔离 Core 加载 HTTP 代理与 Google DNS over TLS 模板，保持公网地址及端口校验，单条 40 MiB、45 秒、视频时长上限 600 秒。未提供账号凭证，未尝试通过站点验证。

| 样例 | 公开来源 | 插件结果 |
| --- | --- | --- |
| [6984138651336838402](https://www.tiktok.com/@barudakhb_/video/6984138651336838402) | [yt-dlp TikTok 提取器测试样例](https://github.com/yt-dlp/yt-dlp/blob/master/yt_dlp/extractor/tiktok.py) | 7.21 秒，未取得媒体 |
| [6718335390845095173](https://www.tiktok.com/@scout2015/video/6718335390845095173) | [AMP 议题](https://github.com/ampproject/amphtml/issues/32219) | 8.82 秒，未取得媒体 |
| [ZMS6nWQFF](https://vm.tiktok.com/ZMS6nWQFF/) | [yt-dlp 议题](https://github.com/yt-dlp/yt-dlp/issues/13330) | 11.36 秒，未取得媒体 |

三次均为 `yt_dlp/extractor:helper_failed` → `yt_dlp/metadata:unavailable` → `page/metadata:no_video`，未进入媒体下载和 MP4 校验。独立匿名 HTTP 对照中，两条长链均曾返回含 WAF challenge 的 HTTP 200 响应；短链返回 302，目标为不同作品 `7508455561915043103`。另一个历史短链 `ZTR45GpSF` 在同一对照中跳到首页。独立 yt-dlp 访问也曾出现 TLS 握手超时。对照使用代理自身的域名解析，不证明插件进程收到相同响应。

离线测试模拟提取工具非零退出和没有视频的 HTTP 200 页面，验证长链与短链都只回退一次且不产生假视频。它不验证站点当前可用性。下一次验收应先取得两条可由匿名访客正常播放的公开链接和仍可跳转的分享短链，再按[公网验证说明](validation.md)复测并核验媒体。
