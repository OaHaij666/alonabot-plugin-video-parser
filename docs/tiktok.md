# TikTok 公开样例复测（2026-12-28）

[议题 #9](https://github.com/OaHaij666/alonabot-plugin-video-parser/issues/9) 在后续新加坡策略对照中取得了长链和短链两条作品的有效 MP4。下表为最初的失败基线。不能根据 HTTP 200、嵌入信息或提取失败断言作品仍然公开、已删除或需要登录。

Linux、yt-dlp 2026.11.23。隔离 Core 加载 HTTP 代理与 Google DNS over TLS 模板，保持公网地址及端口校验，单条 40 MiB、45 秒、视频时长上限 600 秒。未提供账号凭证，未尝试通过站点验证。

| 样例 | 公开来源 | 插件结果 |
| --- | --- | --- |
| [6984138651336838402](https://www.tiktok.com/@barudakhb_/video/6984138651336838402) | [yt-dlp TikTok 提取器测试样例](https://github.com/yt-dlp/yt-dlp/blob/master/yt_dlp/extractor/tiktok.py) | 7.21 秒，未取得媒体 |
| [6718335390845095173](https://www.tiktok.com/@scout2015/video/6718335390845095173) | [AMP 议题](https://github.com/ampproject/amphtml/issues/32219) | 8.82 秒，未取得媒体 |
| [ZMS6nWQFF](https://vm.tiktok.com/ZMS6nWQFF/) | [yt-dlp 议题](https://github.com/yt-dlp/yt-dlp/issues/13330) | 11.36 秒，未取得媒体 |

三次均为 `yt_dlp/extractor:helper_failed` → `yt_dlp/metadata:unavailable` → `page/metadata:no_video`，未进入媒体下载和 MP4 校验。独立匿名 HTTP 对照中，两条长链均曾返回含 WAF challenge 的 HTTP 200 响应；短链返回 302，目标为不同作品 `7508455561915043103`。另一个历史短链 `ZTR45GpSF` 在同一对照中跳到首页。独立 yt-dlp 访问也曾出现 TLS 握手超时。对照使用代理自身的域名解析，不证明插件进程收到相同响应。

## 同一代理的落地页复核

通过插件公网客户端，分别使用 Google、Cloudflare DNS over TLS 复核上述三条样例。六次均在作品页收到 302，最终落到 TikTok 的 `/hk/about`，正文包含 `Hong Kong` 和 `discontinued`。短链先跳到视频路径，之后才跳转至说明页。这能解释本次页面回退为什么没有媒体，不能据此判断作品本身已下架，也不能证明提取器的内部请求得到完全相同的响应。

在同一出口用 Google DoT 重测，三条样例均报告 `page/metadata:region_unavailable`，没有下载到媒体。识别要求官方 HTTPS 主机、指定路径和停服文字同时匹配；普通无视频页面不作此分类。

离线测试模拟提取工具非零退出和没有视频的 HTTP 200 页面，验证长链与短链都只回退一次且不产生假视频。它不验证站点当前可用性。复测步骤见[公网验证说明](validation.md)。

## 新加坡策略对照（2026-12-29）

使用相同工具和默认预算，临时选择新加坡策略，未使用账号凭证。长链 `6984138651336838402` 通过 Google DoT 用时 18.78 秒，得到 540×960、18.667 秒、2,326,230 字节的 H.264/AAC MP4。短链 `ZMS6nWQFF` 通过 Cloudflare DoT 用时 29.88 秒，得到 576×720、41.216 秒、4,492,342 字节的 H.264/AAC MP4，随后通过 Google DoT 也成功。

长链 `6718335390845095173` 未取得媒体。部分重复测试出现 DNS 超时或提取失败；以上是单次成功证据，不代表持续可用。这组公网验证先于加密 DNS 总窗口调整，未验证调整对成功率的影响。
