# 验证说明

## 本地验证

使用 Go 1.27.5。`go.mod` 已固定到 [AlonaBot #566](https://github.com/AlonaBot/AlonaBot/pull/566) 的 SDK 修订 `8b2bb2b0b23c`，可独立构建。请将配套的 `alonabot` 加入 `PATH`，在插件根目录执行以下命令。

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
| 小黑盒 | 已用插件入口下载并校验 `9aec73094aca`（1920×1200，38.6 秒）与 `4a0173103497`（1920×1080，35.0 秒）两条公开视频，均为 H.264/AAC，各连续 3 轮通过，无需浏览器。离线覆盖分享编号、游客接口、页面 MP4、正文筛选、浏览器发现和禁用。 |
| 知乎 | 已用独立视频 `1342930761977176064` 下载并校验 MP4。专栏、回答、想法走公开页面视频来源提取。 |
| TikTok | 已用 `6984138651336838402` 经插件下载并校验 18.67 秒 MP4。复测时 `https://dns.google/resolve` 未取得媒体，改用 `https://8.8.8.8/resolve` 后通过。 |
| YouTube | `jNQXAC9IVRw` 完整下载并校验为 19 秒 MP4。较长样例曾遇到音轨取件超时。 |
| Instagram | 已校验三条视频样例。其中一条源站仅提供静音视频，插件保留静音。 |
| X / Twitter | 已校验状态 `719944021058060289` 的视频。 |

## 授权解析服务

使用合成 MP4 回归测试抖音和小红书的解析服务接入。测试覆盖请求鉴权、媒体取件、文件大小上限和 MP4 校验。解析服务的 Bearer 令牌不会发送给媒体服务器。

## 插件集成测试

修改命令、会话开关或发送逻辑后，在插件根目录运行 `go test -race ./tests/plugin`。`go test -race ./...` 也会运行这组测试。`plugintest` 在临时目录中启动真实 Core 和回环适配器，无需安装 OneBot 或配置账号。

- 管理命令测试检查普通成员权限、私聊限制，以及退出后其他平台重复模板的顺序和令牌。
- 自动解析测试使用无效代理让解析在联网前返回错误，借此验证全局开关、会话覆盖、提及对象、图文链接和媒体消息的处理。
- 投递测试用本地字节代替下载结果，检查视频和附件经过 Core 后的内容、拒收重试与成功后的冷却。真实 MP4 校验由前面的解析服务测试覆盖。

## 音轨和候选验证

将 FFmpeg、ffprobe 加入 `PATH` 后运行 `go test -count=1 -v ./internal/video`。测试用 1 秒 H.264 视频和独立 AAC 音轨构造完整 MP4、分轨、原生静音、音频失败及备用轨样例。以 ffprobe 核对编码和各轨时长（容差 50 毫秒），检查重试顺序及临时文件清理。工具缺失时该媒体测试跳过，不计作通过。音轨存在不等于已验证内容或音画同步。

[TikTok 公开样例复测](tiktok.md)区分站点返回、工具提取与媒体取件结果。

## 解析器公网下载测试

默认不联网。先将 `ffprobe`、`ffmpeg` 和 `yt-dlp` 加入 `PATH`。下例只测三个平台，删除 `VIDEO_TEST_PLATFORMS` 参数则按注册顺序逐站执行。测试在临时 Core 中绑定网络模板，直接调用平台解析器，不读取生产配置、不向会话发送消息。

```sh
env VIDEO_TEST_PUBLIC=1 VIDEO_TEST_PLATFORMS=bilibili,instagram,twitter \
  VIDEO_TEST_PROXY=http://127.0.0.1:7890 VIDEO_TEST_DNS=google \
  go test -count=1 -timeout 25m -v ./tests/parser -run '^TestDownloadPublicVideo$'
```

- `VIDEO_TEST_PUBLIC=1` 是必需开关。用 `VIDEO_TEST_PUBLIC_URL` 测单条公开链接时，不要同时设置平台筛选。批量测试可用 `VIDEO_TEST_QZONE_URL` 提供 QQ 空间公开分享。不要提供私人链接或账号凭证。
- 默认直连、系统 DNS。`VIDEO_TEST_PROXY` 和 `VIDEO_TEST_DNS`（`system`、`google` 或 `cloudflare`）组成测试模板，批量模式只绑定 `instagram,twitter,youtube,tiktok`，单条模式绑定该链接所属平台。可用 `VIDEO_TEST_NETWORK_PLATFORMS` 以逗号分隔的平台名替换绑定范围，其余平台仍直连并使用系统 DNS。
- 每站默认采用插件预算（40 MiB、45 秒、视频时长 600 秒）。如需复测大文件，在命令中加 `VIDEO_TEST_MAX_MIB=120 VIDEO_TEST_TIMEOUT_SECONDS=75`（范围分别为 1–200、1–600）。这是测试专用预算，不能与默认结果混算。`-timeout` 是整轮测试的时限，扩大单站预算时相应调高。
- `VIDEO_TEST_REPORT_DIR` 可指定空目录的绝对路径；省略时创建临时报告目录并打印路径。`report.json` 和 `report.md` 以平台、网络模式、DNS 和预算为比较依据。`elapsed_ms` 为单条解析下载耗时，不含独立的 ffprobe 复核。`failure_stage` 是与最终分类一致的最后一个失败阶段（无匹配时为 `parse`），`reason` 是最终分类；按 `failed_steps` 查看失败及回退顺序。成功文件的 `audio_codec=none` 表示未检测到音轨。
- `missing` 表示没有样例，`recognition_only` 表示只支持识别，均不计为成功。`failed` 表示匹配、下载或复核失败，`success` 表示文件已通过验证。每条样例结束时清理下载文件；失败后仍继续运行其余平台并生成报告，最终测试返回非零状态。报告不包含原始地址、标题或凭证。

## 公开分享边界复核（2026-12-29）

- B 站公开合集 `BV1et411b73Z` 共 314 集。默认 40 MiB、45 秒直连实测 P284 与 P286 分别为 163.70、116.33 秒，对应公开详情的 164、117 秒，均为 H.264/AAC；越界 P315 未返回媒体。默认与显式 P1 使用同一去重键，其他分集独立。不同短链在展开前不推断为同一作品。
- [B 站视频动态](https://t.bilibili.com/1282059312837951512)、[转发动态](https://t.bilibili.com/1280539199371477012)及[图文对照](https://t.bilibili.com/1282024399080259608)匿名详情均返回 `-352`，同一出口带有效登录态后均返回 `0`。前两条分别定位到 `BV1J8UKzoEa4`、`BV1voCLzaEbf`，这两个稿件的匿名播放查询均返回一条流；图文无视频。随后在临时 Core 中直接用两个 BV 号完整游客下载并经 ffprobe 验证，均为 1280×720 H.264/AAC（60.01 秒、268.27 秒）。这两步未合并为一次动态分享触发的真实聊天投递。
- [视频号分享](https://weixin.qq.com/sph/AuCZlx1A3C)和[图文对照](https://weixin.qq.com/sph/AKYKNxmZVb)均跳到官方预览页，匿名 HTML 内容相同。[小黑盒帖子](https://www.xiaoheihe.cn/app/bbs/link/187550351)和[分享链接](https://www.xiaoheihe.cn/bbs/post_share?link_id=31607282a342)也只返回相同的页面框架。这组静态页面未提供可验证的直链，不能由空框架判定帖子为图文或已删除。样例来自[参考项目的公开测试清单](https://github.com/Zhalstar/astrbot_plugin_parser/blob/cbac0fe4263b4b1df3fa63ad71df9d357dd028a3/tests/parsers/cases.toml)。

## B 站登录验证

公开出码接口已验证返回一次性挑战，未使用真实账号确认。离线测试使用模拟 B 站响应和临时 Core，覆盖管理员私聊发码、确认保存、实时验证、失效、临时失败、取消和退出。测试检查凭证仅用于固定的状态、播放和动态详情接口，不跟随重定向，不传给媒体地址或外部解析服务；动态取到原稿件后不再使用凭证。

用手填凭证查询状态实测返回 `isLogin=true`。`BV1et411b73Z` P284 的 HTML5 游客与登录请求返回相同的单流和声明大小，两者均未按请求档位返回；这不是对会员清晰度或实际分辨率的验证。真实扫码确认后的凭证下发以及从动态分享触发真实聊天投递仍待联调。
