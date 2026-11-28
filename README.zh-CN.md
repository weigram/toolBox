# toolBox

[English](README.md) | 简体中文

[![build](https://github.com/weigram/toolBox/actions/workflows/build.yml/badge.svg)](https://github.com/weigram/toolBox/actions/workflows/build.yml)

一个很小的插件平台，装你每天都要用的那些工具——网页版 AI 聊天、终端、Docker
Compose 项目、hosts 文件、你自己的本地页面——都放在一个原生窗口里。每个工具都是一个
**插件**：左侧栏里一个入口图标，自己的标签和内容区。

用 [mygo](https://github.com/egoist/mygo) 写的：纯 Go、没有 cgo、没有前端构建。界面是
mygo 自己画的原生 UI，网页跑在系统自带的 WebView（macOS 上是 WKWebView）里，一个二进制
十几到二十几 MB。

```
┌────┬──────────────────────────────────────────────────────┐
│    │ ChatGPT × │ Claude × │ ＋        ← 当前插件自己的标签 │
│ ▣  ├──────────────────────────────────────────────────────┤
│ ▣  │                                                      │
│ ▣  │     插件画什么就是什么：聊天页面、终端、Compose       │
│ ▣  │     项目列表……                                        │
│ ▣  │                                                      │
│    │                                                      │
│ 🧩 │                                                      │
│ 📋 │                                                      │
│ ⚙  │                                                      │
└────┴──────────────────────────────────────────────────────┘
 左侧栏：每个插件一个入口，然后是 插件 · 日志 · 设置
```

## 下载

编译好的包在 [Releases](https://github.com/weigram/toolBox/releases) 里：

| 平台 | 文件 |
| --- | --- |
| macOS，通用包（Intel 与 Apple 芯片都行） | `toolBox.zip`（里面是 `.app`）、`toolbox-<version>.dmg` |
| Windows，64 位 | `toolbox-setup-<version>-amd64.exe`（安装版）、`toolBox.exe`（免安装） |
| Linux，64 位与 arm64 | `toolbox-<version>-linux-<arch>.tar.gz`（带 `install.sh`）、`toolbox_<version>_<arch>.deb` |

这些包都没有用付费证书签名。macOS 上第一次打开要右键 →「打开」，或者执行
`xattr -dr com.apple.quarantine toolBox.app`；Windows 上在 SmartScreen 里点
「更多信息」→「仍要运行」。Linux 需要 WebKitGTK 4.1 与 GTK 3（Debian / Ubuntu 是
`libwebkit2gtk-4.1-0`，Fedora 是 `webkit2gtk4.1`）。

## 里面有什么

| 插件 | 做什么 | 需要 |
| --- | --- | --- |
| **chatBox** | 把网页版 AI 聊天聚合到一起：每个聊天一个标签，左侧 Dock 列出固定和打开的聊天，每个聊天可以有自己的代理、CSS 与 JS。就是原来的那个应用，现在是一个插件。 | — |
| **终端** | 本地终端：多标签、配色方案、字体与滚回。设置参考 Motty，不连接远程主机。 | 本机的 shell |
| **Compose 管理** | 一个工作区里管多个 Docker Compose 项目：侧栏目录树，Logs / Editor / Services 三个标签，启停、日志、端口冲突检测。 | Docker 与 compose 插件 |
| **Switch Hosts** | hosts 文件管理器：多份本地与远程 hosts 源、文件夹与组合，一键写进系统 hosts。SwitchHosts 的纯 Go 重写版移植。 | 写 hosts 需要管理员权限 |
| **启动器**（在「应用」页） | 把你自己的本地 web 应用（`http://localhost:3000`、本地 `.html`）和命令应用（`go run .`、一个脚本）放进 toolBox 里跑，每个都在左侧栏有一个入口。 | — |

![插件管理：启用、移除、安装](docs/plugins.png)

![终端插件](docs/terminal.png)

## 平台

- **左侧栏就是整个应用菜单**：每个插件一个图标，然后是插件管理（🧩）、日志（📋）和
  设置（⚙）。**图标可以上下拖着排序**；关掉的插件保留目录与数据，只是不再出现。
- **每个插件自己管顶部那一行**：chatBox 画它打开的聊天，终端画它的 shell，没有标签的
  插件得到一条同高度的空带——绝不会显示别的插件的标签。
- **插件管理**（左侧栏的 🧩）：启用 / 关闭、移除、打开插件自己的设置（那一行上的齿轮），
  以及安装——从 GitHub 仓库（`owner/repo`）、本机的一个文件夹，或者一个 zip。
- **两类插件**：**内置**插件是 Go 代码，用 mygo 自绘原生 UI，可以嵌 WebView（chatBox、
  终端、Compose、Switch Hosts）；**JS 插件**是一个目录加 `plugin.json` 和 `index.js`，
  跑在 goja 上，返回平台定义的 `Page` 模型（区块、卡片、列表、链接）由平台统一渲染，
  所以每个 JS 插件看起来都像这个应用的一部分。JS 插件可以用 `host.setting`、
  `host.storage`、`host.log`、`host.t`，设置表单由 `plugin.json` 的 `settings` 生成。
  见 [docs/PLUGIN_GUIDE.md](docs/PLUGIN_GUIDE.md)。
- **日志**（📋）显示应用和插件打的日志，可以按插件筛，插件加载失败时原因就写在这里。
- **全局快捷键**（设置里）：任何应用里都能显示 / 隐藏窗口。按一次键就录下来，打开之前
  先向系统确认这个组合抢不抢得到，默认不启用。窗口右上角的图钉让它浮在别的应用之上。
- **关窗口不等于退出**：只是收起来，快捷键照旧可用；`⌘Q` 才是退出。
- **深色 / 浅色**跟随系统。

## chatBox 插件

点左侧栏那个入口就是聊天聚合器：Dock 列出固定和打开的聊天，顶部是聊天的标签，其余是页面。

- **内置聊天**：ChatGPT、Claude、Gemini、DeepSeek、豆包、Kimi、通义千问、智谱清言、
  文心一言、腾讯元宝、Grok、Mistral、Perplexity、Copilot——都是普通聊天，可以改名、
  改网址、删掉、一键恢复。
- **自己添加**：名称、网址、图标（PNG / JPEG / GIF / WebP / BMP / SVG / ICO），或者按
  页面的 `<title>` 与 `<link rel="icon">` 自动识别。
- **固定的聊天**关掉标签也留在 Dock 最上面，固定的图标可以上下拖着排序；它们下面才是
  当前打开的。
- **每个聊天各自的代理**：跟随系统、直连，或者自己的 http / https / socks5 代理——这个
  聊天的页面发出的**所有**请求都走它，别的聊天不受影响。macOS 上需要 14 或更新。
- **每个聊天各自的 CSS 与 JS**：CSS 在页面脚本之前注入，JS 在 `DOMContentLoaded`
  之后跑；保存后立刻作用到已经打开的页面，不用刷新。
- **网页里是浏览器的右键菜单**：后退、前进、重新载入、复制选中文字、复制**所选内容的
  链接**（带 `#:~:text=` 片段）、用它搜索、在浏览器中打开当前页、检查元素。
- **地址栏可编辑**（默认收起，在聊天自己的设置里打开），标签可以拖着排序。

## 编译与运行

需要 **Go 1.27.3 或更新**（`go.mod` 的要求）。

```sh
make run     # go run .
make test    # 视图与插件，不需要开窗口
make build   # macOS 上是 build/<os>-<arch>/toolBox.app
```

三个平台都能在任意一台上打——mygo 不需要 cgo，网页用的是系统自带的 WebView，运行时才
加载。mygo 有后端的是 **macOS、Windows、Linux，各自 amd64 与 arm64**；其它架构能编出
文件，但启动时只会报 `… is not supported yet`。

| 目标 | 命令 | 产物 |
| --- | --- | --- |
| macOS | `go tool mygo build -platform darwin/universal` | `.app`、`.dmg` |
| Windows | `go tool mygo build -platform windows/amd64` | `toolBox.exe`，装了 NSIS 还有安装包 |
| Linux | `go tool mygo build -platform linux/amd64` | 带 `install.sh` 的 `.tar.gz`、`.deb` |

名字、bundle id、版本和签名身份都在 `mygo.json` 里。`make build` 会用
`toolBox Self-Signed` 这个身份签名——`scripts/sign-selfsigned.sh` 生成一次，这样每次
重新编译都是**同一个应用**，权限（写 hosts、钥匙串）不会因为换了签名而重来一遍。CI 上
没有这个身份，所以那边用临时签名（`-sign -`）。

## 数据放在哪

macOS 上是 `~/Library/Application Support/toolBox`（其它平台可用 `TOOLBOX_HOME` 指定；
`CHATBOX_HOME` / `MYCHATBOX_HOME` 仍然认识，改名之前的目录会在第一次启动时整体搬过来）：

```
chats.json          chatBox 插件的聊天，含各自的代理与 CSS/JS
icons/              聊天图标
plugins/            装进应用的 JS 插件
pluginsData/<id>/   每个插件自己的数据
pluginsEnabled.json 哪些插件开着
railOrder.json      左侧栏的顺序
window-state.json   窗口上次的位置
```

Cookie 与网站数据在系统 WebView 自己的目录里（`~/Library/WebKit/app.toolbox.desktop/`），
配了代理或独立会话的聊天各有一份。

## 写一个插件

JS 插件就是一个目录，里面 `plugin.json` 和 `index.js`：

```json
{
  "id": "hello",
  "name": "Hello",
  "version": "1.0.0",
  "main": "index.js",
  "settings": [{ "key": "greeting", "label": "问候语", "type": "text" }]
}
```

```js
// index.js —— 返回一个 Page，由平台来画。
function home() {
  var who = host.setting("greeting") || "Hello";
  host.storage.set("visits", (host.storage.get("visits") || 0) + 1);
  return {
    title: "Hello",
    sections: [{
      cards: [{ title: who, subtitle: "第 " + host.storage.get("visits") + " 次打开" }]
    }]
  };
}
```

从插件管理里安装它（一个文件夹、一个 zip，或者一个 GitHub 仓库），然后打开。完整的字段、
`Page` 模型和 `host` API 见 [docs/PLUGIN_GUIDE.md](docs/PLUGIN_GUIDE.md)，平台的设计笔记在
[docs/PLATFORM.md](docs/PLATFORM.md)。

## 代码结构

```
main.go            启动：名字、版本、数据目录、窗口
app.go             应用状态：窗口、对话框、设置、快捷键、日志
platform.go        外壳：左侧栏、当前插件、插件管理
plugin/            插件框架：Manifest、Plugin、Host、Page、注册表，
                   以及 JS 插件的 goja 运行时
plugins/chatBox/   聊天聚合：聊天、Dock、标签、代理、注入
plugins/terminal/  PTY 会话与终端界面
vt/                终端用的 VT 模拟器
plugins/composeManage/  Docker Compose 项目
plugins/switchHost/     hosts 文件管理器
plugins/launcher/       在 toolBox 里跑 web 应用与命令应用
plugins_embed.go   内置插件，编译进二进制
plugin_install.go  从仓库 / 文件夹 / zip 安装
launchermanager.go 「应用」页：添加与编辑应用
settings.go        全局设置；logs.go 日志视图
widgets.go         图标与界面里那些小控件
third_party/mygo   mygo，含「每个 session 可单独走代理」的补丁
tools/             mkicon（画应用图标）、watchbuild（改完自动构建）、
                   testproxy（只打日志的 CONNECT 代理）、iconinset、transparency
scripts/           sign-selfsigned.sh 与相关说明
```

## 开发

```sh
make test    # ui.NewTester 驱动视图；插件各自有自己的测试
make vet
make watch   # 改完任何 .go / 资源就自动 make build
```

`make watch` 轮询文件时间，改动静默一秒后自动构建，所以
`build/darwin-arm64/toolBox.app` 永远是最新的；改错了编译不过时它只打日志、继续盯着。

应用里留了一个只在环境变量存在时才生效的自检：打开一个聊天、等页面加载、打印结果、
把窗口截图存下来，然后退出：

```sh
TOOLBOX_DEBUG_CAPTURE=/tmp/shot.png TOOLBOX_DEBUG_URL=https://example.com/ go run .
```

配套还有：`TOOLBOX_DEBUG_DIALOG=plugins|library|editor|settings|proxy` 先打开某个对话框，
`TOOLBOX_DEBUG_PLUGIN=terminal` 先打开某个插件，`TOOLBOX_DEBUG_PLUGIN_SETTINGS=<id>`
打开它的设置，`TOOLBOX_DEBUG_MENU=1` 把网页右键菜单打进日志，
`TOOLBOX_DEBUG_RECORD=Super+Shift+K` 录一次快捷键，
`TOOLBOX_DEBUG_LOG=<文件>` 把日志写进文件。（`CHATBOX_DEBUG_*` 和
`MYCHATBOX_DEBUG_*` 也还认。）

## 已知限制

- 只在 macOS 上验过；Windows 与 Linux 的包由 CI 产出，但没有人真的点过它们。左侧栏、
  终端、以及只在 macOS 上有的那几块（Switch Hosts 的提权提示、每个聊天的代理）是最先
  会暴露移植问题的地方。
- 终端只连本地 shell，没有 SSH、没有分屏、不恢复会话。
- JS 插件能用 `Page` 模型画页面、保存自己的数据；它不能嵌 WebView，也不能自绘原生控件
  （内置 Go 插件可以）。`host.fetch` 还没做。
- 插件管理支持从 GitHub 仓库、文件夹、zip 安装；还没有插件市场、版本号和自动更新。

## 许可

内置的 mygo 是 MIT，见 [third_party/mygo/LICENSE](third_party/mygo/LICENSE)。
本应用自己还没有 LICENSE 文件，决定用哪个就放一份到根目录。