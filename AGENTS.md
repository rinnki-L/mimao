# AGENTS.md — mimao 工作说明书（Go + MyGo）

> 随仓库走（入库）。`LESSON.md` 是 Flutter 时代的踩坑账本，已归档到本机 `doc/legacy-flutter/`，
> 不再随仓库走；Go 时代的具体坑记进本文「已知缺口」或新开 `doc/` 笔记。

## 这个仓库是什么

聚合漫画 / 音乐 / 小说的本地媒体应用，**纯 Go + MyGo v0.11.1 原生 UI 重写**（自绘窗口，无 cgo、无 webview、无前端构建）。
旧 Flutter + Material 3 实现在切走前留在 git 历史（见提交「切换为 Go + MyGo 原生实现」），需要对照时
`git show <sha>:lib/...` 即可。番剧模块已下线，不重建。

- 模块：`internal/comic`（Venera JS 源，goja 承载）、`internal/music`（酷狗概念版 API）、`internal/novel`（Legado 书源 + 本地书）。
- 壳：`internal/shell`（三态导航、主题、设置、模块注册）。
- 共享底座：`internal/core`（SQLite、设置、`media_entries` 投影、HTTP、`Module` 契约、主题种子色）。

## 谁的判断优先

1. 源码、`go.mod`、`mygo.json`、`.github/workflows/ci.yml` —— 当前行为的唯一判据。
2. 本文下面的架构、边界、模块、验证各节。
3. 本机 `doc/`（gitignored，设计留档与 `doc/references/mygo` 上游源码软链）——只作旁证，冲突以源码为准。

## 架构与边界铁律

依赖方向，改 import 前先确认：

1. `internal/core` **不 import 任何模块**（只 import 标准库与 `mygo/ui`）。
2. 三个模块 `internal/{comic,music,novel}` **互不 import**，只依赖 `internal/core` 与 `mygo/ui`。
3. `internal/shell` **不 import 任何模块**，只依赖 `internal/core`。
4. 只有 `main.go` 允许 import 三个模块并做装配与注册。

模块 UI 放在 `internal/<module>/ui`（package `<module>ui`）。因 `Module.View` 需要调用它、它又需要模块的
导出字段，`ui` 包不能反向 import 模块包，当前用「反射/接口读取 `*Module` 导出字段」解环；改这块时保持无 unsafe。

### 存储与双记账

- SQLite（`modernc.org/sqlite`）。`core.OpenStore` 建 `app_settings` 与 `media_entries`；模块用同一个连接建
  自己的 `<module>_*` 表（逻辑独立、物理同库）。
- **模块内部表是权威**，`core.media_entries` 只是统一书架投影。投影只挂在**持久化点**：写完内部库同函数调用
  `deps.Store.SyncMediaEntry`；壳只读公共列，绝不解析模块私有 payload。
- 打开动作回写校正（漫画 `History.Open` 等），失败不挡导航。

## UI 纪律（MyGo）

- 读 `.agents/skills/mygo-maintenance/SKILL.md` 与 `doc/references/mygo/ui/doc.go`；**不缓存 `*ui.Context`
  与 `Element` 到结构体字段**，用稳定 `c.Key`、`Handle`、`Services`。
- 视图只读状态、经显式动作改状态；慢 I/O 与网络用 goroutine + `Window.Update`，切换页面/关键词时丢弃过期结果。
- 样式唯一事实源：`internal/core/theme.go` 的种子色与圆角；主题用 `c.Theme()` / `ui.LightTheme()` /
  `ui.DarkTheme()` + `WithAccent`。不写死颜色数组、不另起第二套 token。
- 空态写「为什么空 + 下一步做什么」；错误态给可操作下一步；破坏性操作二次确认或可撤销。

## 验证分工（本地门禁）

```bash
gofmt -l .                                   # 必须有 0 输出
go vet ./...                                 # 静态
go test -race -count=1 ./...                 # 测试（含 ui.NewTester 无窗测试）
go list -f '{{.Dir}}' ./... | while read d; do go tool mygo vet "$d"; done   # MyGo 生命周期检查
go tool mygo build -platform linux/amd64     # 打包冒烟（另含 deb/rpm/PKGBUILD）
```

- `mygo vet` 只接受**目录**参数，不接受 `./...`（会报 `chdir ./...`）。
- 真窗验收：`go tool mygo dev`；发布构建：`go tool mygo build`（平台、格式见 `-h`）。本机 Linux 可直出
  deb/rpm/PKGBUILD/tar.gz；Windows NSIS 安装包与 macOS dmg 需对应平台或按 CI。
- `mygo doctor` 检查环境（go/gtk/webkit 必备；bun/nsis/osslsign/cargo/zig 可选）。

## 目录职责

| 目录 | 职责 |
| --- | --- |
| `main.go` | 装配三模块、主窗口、托盘 |
| `internal/core/` | `Store`（SQLite/设置/投影）、`AppDataDir`、`HTTPClient`、`Module` 契约、主题种子色 |
| `internal/shell/` | 三态导航（入口拼贴 / 模块层 / 统一书架）、设置抽屉、模块注册与失败隔离 |
| `internal/comic/` | `engine/`（goja JS 源、桥、DOM 子集、池）、`request/`、`data/`（权威表/投影/进度）、`cbz/`、`ui/` |
| `internal/music/` | `client/`（签名/加密/身份）、`api/`（一端点一文件）、`player/`（状态机）、`models/`、`ui/` |
| `internal/novel/` | `analyzer/`、`js/`、`engine/`、`local/`、`search/`、`source/`、`data/`、`backup/`、`ui/` |
| `doc/` `tmp/` | 本机资料库与临时区，均 gitignore；上游源码参考在 `doc/references/` |

## 模块要点（简）

- **漫画**：Venera manifest（`enabled` 缺失按 true）；章节 URL `mimao-ep://<key>/<comicId>/<epId>`（三段
  `encodeURIComponent`，只解码一次）；唯一进度写入口 `ProgressRecorder`→权威行→同事务投影；源导入顺序
  fetch→parse→pool.register→save，失败回滚。
- **音乐**：信封协议 AES-128-CBC / RSA / MD5、设备身份 `ensureDevice`；播放链 `user_verify → song_auth →
  tracker`；8 档音质、默认 higher(320)、business 仅回退 standard(128) 一次；匿名 business/35002 →「请先登录
  酷狗账号后播放」；错误与日志不写凭证。
- **小说**：Legado 原始 JSON 为权威；`java.put/get` 按 sourceKey 跨阶段持久化；本地书走同一个
  `NovelOnlineEngine`（虚拟源分流），目录导入落库、文件缺失显式探测；备份合并是纯函数，上传是合并写。
- **已知缺口（未假装实现）**：音乐真实音频解码引擎未注入；漫画在线下载器/图片缓存/挑战 WebView/连续滚动缩放；
  小说真 WebDAV 与加密备份包、备份执行层、词典/标签/主题包/TTS/书源调试页；若干长尾 API 端点。UI 里对这些
  均显示明确占位文案。

## 提交

Conventional Commits + scope：`feat(comic): …`、`fix(music-ui): …`、`chore(deps): …`。一个 commit 一个目标，
body 写清验证了什么、没验证什么。不提交 `doc/`、`tmp/`、`build/`、`.mygo/`。

## 许可

GPL-3.0。上游来源与署名见 `NOTICE`；搬码即衍生作品，保留上游许可与版权声明。
