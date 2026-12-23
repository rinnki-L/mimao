<div align="center">

<h1>mimao</h1>

<img src="resources/icon.png" alt="mimao" width="200"></img>

<img alt="license" src="https://img.shields.io/badge/license-GPL--3.0-blue.svg?style=for-the-badge"></img>
<img alt="Go" src="https://img.shields.io/badge/Go-1.27+-00ADD8?style=for-the-badge&logo=go&logoColor=white"></img>
<img alt="MyGo" src="https://img.shields.io/badge/MyGo-v0.11-6f42c1?style=for-the-badge"></img>

<p>一个把 <strong>漫画 · 音乐 · 小说</strong> 聚到一处的本地媒体应用。使用 <strong>Go + MyGo</strong> 原生自绘界面,
纯本地运行、无需自建服务器、无 cgo / 无 webview / 无前端构建。</p>

</div>

## 支持平台

- Windows / Linux / macOS（MyGo 原生窗口；Windows 为首发目标）
- Android / iOS（MyGo 支持，次要优先级）

## 功能

- 统一的壳：入口拼贴 / 模块层 / 统一书架三态导航，九态主题色 + 明暗跟随系统
- 漫画模块：Venera 社区 JS 源引擎（goja 承载）、收藏 / 历史 / 进度、CBZ 本地导入、阅读器
- 音乐模块：酷狗概念版 API（签名 / 加密 / 播放链 / 歌单 / 歌词 / 听歌上报），播放状态机
- 小说模块：Legado 书源引擎、本地 TXT / EPUB / Markdown、跨源搜索、五布局书架、阅读器、WebDAV 备份（规划）

## 开发与构建

```bash
go tool mygo doctor            # 检查环境（Go / GTK / WebKit）
go tool mygo dev               # 开发运行，实时重载
go test ./...                  # 无窗 UI 测试
go tool mygo vet .             # MyGo 生命周期检查（须传目录，不用 ./...）
go tool mygo build -platform linux/amd64
```

## 来源与许可

三模块的规则引擎 / 协议语义分别对照 Venera、legado、EchoMusicNext 移植，均为 GPL-3.0；
详见 `NOTICE` 与 `LICENSE`。旧 Flutter 实现保留在 git 历史。
