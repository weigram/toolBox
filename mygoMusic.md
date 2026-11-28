---
domd-id: 024fd936-f23a-4d4b-862f-360d7cd90187
---

# MyGo Music：UI 设计风格、插件系统与自定义能力分析

> 项目：<https://github.com/egoist/mygo-music>
> 版本：0.1.24（以仓库 `mygo.config.ts` 为准）
> 定位：**一个用 Go + MyGo 编写的原生桌面音乐播放器，没有 WebView**。开箱即用本地文件，其余一切（在线音乐、播客、电台、评论、账号、自定义页面）都由插件提供。
> 本文档基于仓库源码（`README.md`、`internal/plugin/`、`internal/app/`、`internal/music/`、`examples/demo-plugin/`、`website/`）整理。

---

## 目录

1. [总体技术架构](#1-总体技术架构)
2. [UI 设计风格](#2-ui-设计风格)
3. [插件系统实现方式](#3-插件系统实现方式)
4. [插件能达到的自定义程度](#4-插件能达到的自定义程度)
5. [插件开发结构](#5-插件开发结构)
6. [安全模型与权限](#6-安全模型与权限)
7. [示例与发布流程](#7-示例与发布流程)

---

## 1. 总体技术架构

| 层 | 技术选型 | 说明 |
| --- | --- | --- |
| 应用外壳 | **Go** + [MyGo](https://github.com/egoist/mygo) UI 框架 | 原生渲染，**不使用 WebView**（`linux.webview: false`） |
| 界面 | MyGo 自绘 UI（`ui.*`、`glass.*` 材质） | 主题、调色板、动画、材质都在 Go 中声明 |
| 插件运行时 | **MoeForge/moejs**（`moejs` + `eventloop` + `webapi`） | 每个插件一个独立 JS 运行时，内嵌 V8 |
| 插件语言 | **JavaScript / TypeScript**（单个 `index.js` / `index.ts`） | 无需构建，跨平台同一份代码 |
| 播客转写 | sherpa-onnx + Qwen3-ASR | 播放时在设备端转写字幕 |
| 官网 | Solid.js + Vite（`website/`） | 插件市场页，通过 GitHub topic 抓取 |

核心设计理念一句话概括：**应用本体只做"播放器主体"，所有"音乐来源"都抽象成统一的 `music.Source` 接口，而插件就是"用 JavaScript 实现的 Source"。**

```
        ┌───────────────────────────────────────────┐
        │  MyGo Music 应用 (Go)                      │
        │  ┌─────────────┐   ┌──────────────────┐   │
        │  │  UI (MyGo)  │   │  music.Source 接口 │   │
        │  └─────────────┘   └────────┬─────────┘   │
        └─────────────────────────────┼─────────────┘
                                      │ 实现
                  ┌───────────────────┴───────────────────┐
                  │  internal/plugin (Plugin 适配器)        │
                  │  每个插件 = 一个 moejs 独立 V8 运行时     │
                  └───────────────────┬───────────────────┘
                                      │ 加载
            ┌─────────────────────────┼─────────────────────────┐
            │ plugin.json + index.js  │  plugin.json + index.js  │
            │  (在线音乐插件)          │  (播客/电台插件)          │
            └─────────────────────────┘                         └── ...
```

---

## 2. UI 设计风格

### 2.1 整体视觉基调

- **原生、克制、类 Apple Music 的现代桌面风**：侧边栏 + 主内容区 + 浮动播放栏的标准三段式布局。
- **自绘而非 Web**：所有像素由 MyGo 绘制，因而能做到窗口级材质（vibrancy）、原生感圆角与弹簧动画。
- **羊皮纸 + 朱红点缀（官网）**：官网采用 `Fraunces` 衬线体 + `Noto Serif SC` 的"纸质"风格，背景是暖调米色 `#fbf7f1`，强调色为朱红 `oklch(0.6 0.21 24)`——这是**品牌层**的风格；**应用本体**则走苹果式的中性灰白。

### 2.2 调色板（应用本体，`internal/app/ui_kit.go`）

调色板分为**浅色 / 深色**两套，以 Julia 结构体 `palette` 定义：

| 语义 | 浅色 | 深色 |
| --- | --- | --- |
| `bg` 内容背景 | `#ffffff` | `#141416` |
| `sidebar` 侧边栏 | `#f4f4f6` | `#1c1c1f` |
| `text` 正文 | `#1d1d1f` | `#f5f5f7` |
| `muted` 次要文字 | 黑 62% 透明 | 白 56% 透明 |
| `faint` 更弱文字 | 黑 32% 透明 | 白 30% 透明 |
| `hairline` 分隔线 | 黑 7% 透明 | 白 7% 透明 |
| `hover` / `press` 交互态 | 黑 4% / 8% | 白 6% / 10% |
| `accent` 强调色 | `oklch(0.6 0.21 24)`（朱红） | `oklch(0.66 0.2 22)` |
| `onAccent` 反白文字 | `#ffffff` | `#ffffff` |
| `cardShade` 卡片阴影 | 黑 16% | 黑 45% |

- 强调色通过 `useAccent()` 注入 MyGo 主题（`Accent / AccentText / AccentHover / AccentPressed`），hover/press 用 `MixOklab` 在黑/白方向微调，保证按钮按下时"变深（浅色）/变亮（深色）"。
- 选区色 `Selection` 用强调色的 30% 透明。
- 颜色在 `Oklch` 色彩空间中表达，色相一致、明度自知，便于自动生成 hover/press 变体。

### 2.3 布局与尺寸（`internal/app/ui_main.go`、`ui_pages.go`）

- **侧边栏固定宽度 `sidebarWidth = 232`**，内容区自适应。
- **页面内边距 `pagePad = 40`**，板块间用 34px 上间距。
- 标题字号体系：
  - 页面主标题：`30px / 700 / 字距 -0.6`
  - 板块标题：`19px / 700 / 字距 -0.3`
  - 副标题（eyebrow）：`12px / 600 / 字距 +0.4 / muted`
- **卡片网格**：`columns()` 根据内容宽度与最小卡宽动态计算列数（最少 2 列），保证不同窗口宽度下排布稳定。
- **浮动栏**：顶栏与播放栏浮在可滚动页面之上（`positioned` 覆盖绘制），页面在下方滚动，并用 `glass.ScrollEdge` 做滚动边缘的渐隐。

### 2.4 材质与质感（`glass` 插件）

- 依赖 MyGo 的 `plugins/glass`：
  - `glass.ScrollEdge{Hard: true}` —— 顶栏/播放栏的**硬边毛玻璃**滚动遮罩。
  - `glass.Blur{Radius: 16, Mask: LinearGradient}` —— Now Playing 封面墙的**渐变模糊**，还原 Apple Music 的视觉层次。
- 窗口开启 `Vibrancy()` 时，根背景设为透明，让系统材质透出。
- 封面卡使用**大圆角 + 深投影**：`Radius(radius)` + `Shadow(0, 30, 60, -12, rgba(0,0,0,0.55))`，并带可变半径的**高光着色器（glare shader）**，模拟玻璃反光。

### 2.5 动效语言

- **以弹簧（Spring）为主**，而非线性缓动：
  - 播放/暂停图标切换：`Spring{Duration: 340ms, Bounce: 0.3}`，一个缩小的同时一个放大淡入。
  - Now Playing 开合：`npSpring = Spring{Duration: 340ms}`，从播放栏封面"生长"出来、缩回封面。
- **尊重"减少动态"偏好**：系统要求低动态时，改为 `NonMotion` 的纯淡入淡出（`npFade`，200ms）。
- **微交互**：图标按钮 hover 出现柔和圆形底、按下有轻微位移（`ui.Pose`）；颜色过渡 `AnimateColor` 120ms。

### 2.6 Now Playing 与歌词舞台

- Now Playing 覆盖整窗，打开时**从下向上滑入**（或从封面生长），并同步切换窗口按钮主题（`ThemeDark`）。
- **歌词舞台（Stage）三种风格**（致敬 [folia-major](https://github.com/chthollyphile/folia-major)）：
  - `Flow`（经典流动）
  - `Steps`（错落分行、逐句弹入）
  - `Tilt`（拆成数行大字，其中一行倾斜，逐字放大）
- 支持"逐词点亮"（timed words）、翻译行、以及词落时的**火花粒子**（`stageSparks`，可开关）。
- 另有 `cover wall`（封面墙）、队列、随机/循环、macOS 刘海播放器（Notch）、托盘、媒体键。

### 2.7 信息架构

- 左侧导航：Home、Liked、Saved Albums、Stations、Shows，以及**插件自定义页**。
- Home 页：问候语 + 日期 → 插件提供的"今日推荐卡" → 各板块（tracks / albums / artists / playlists / shows / stations / links）。
- 搜索、专辑、艺人、歌单、播客、评论、设置等均有独立视图文件（`ui_search.go`、`ui_album.go`、`ui_artist.go`、`ui_playlist.go`…）。
- **骨架屏（skeleton）+ shimmer** 用于列表加载态，保证首屏体感流畅。

> 小结：UI 风格 = **原生自绘 + Apple Music 式布局 + Oklch 语义调色板 + 玻璃材质 + 弹簧动画 + 可切换歌词舞台**。官网另有一套"暖纸 + 朱红衬线"的品牌视觉。

---

## 3. 插件系统实现方式

### 3.1 一句话原理

**插件 = 一个文件夹**（放在应用的 `plugins` 目录里），包含一个 `plugin.json`（清单）+ 一个 `index.js`/`index.ts`（逻辑）。应用通过 `internal/plugin` 包把每个插件包装成实现了 `music.Source` 接口的对象；`music.Source` 的每个方法正好对应插件导出的一个同名函数。

### 3.2 数据结构（`internal/plugin/plugin.go`）

```go
type Manifest struct {
    music.Info              // id / name / version / playback / settings / navigation
    Main           string   // 入口文件，默认 "index.js"
    MinAppVersion  string   // 兼容的最旧应用版本，如 "0.1.8"
    Permissions    Permissions   // network / process
    RequestHeaders []RequestHeaders // 图片/音频请求要带的头
}
```

- `Load(dir, dataDir)`：读取 `plugin.json`、校验 `id`/`main` 不越出插件目录、校验 `minAppVersion`，然后**只编译不运行**（`moejs.Compile` / `CompileTS`），并记录导出了哪些函数（`mod.Exports()`）。
- `Discover(dir, dataDir)`：扫描插件目录，**单个插件加载失败只记日志、不影响其它插件**。
- 运行期：`Plugin` 持有 `vm{ rt *moejs.Runtime; loop *eventloop.Loop; api *webapi.API }`，**懒启动**（第一次调用时才创建运行时），且支持**卡死后自动重启**。

### 3.3 调用链路

```
UI/播放器 → music.Source 方法
        → Plugin.call(method, params, out)          // 30s 超时
        → v.loop.RunOnLoop(ask(method, ...))        // 切到插件事件循环
        → rt.Export(method) → 调用插件导出的函数
        → helper (Promise.resolve(fn(arg)).then(ok, fail))
        → ok(json) / bad(code, message)
        → JSON 反序列化回 Go 结构体
```

关键机制：

1. **统一参数/返回**：所有导出函数接收**单个对象参数**，返回一个值或 Promise。
2. **`exports` 白名单**：编译后就知道插件导出了哪些函数；没导出的方法，应用直接当作 `ErrUnsupported`（"不用就不显示"）。
3. **错误码协议**：插件 `throw new Error()` 时带上 `code`，应用据此决定行为：
   - `signIn` → 提示登录
   - `setup` → 跳到插件设置
   - `unavailable` → 无法播放
   - `unsupported` → 插件不支持
   - 其它 → 直接显示 message
4. **超时与卡死处理**：单次调用 30s；登录等待 5 分钟；若插件 1s 内不接手任务判定为"卡死"则销毁运行时并重启；**内存上限 256MB**，超限即重启。
5. **数据持久化**：插件自己的数据（settings / storage / granted）以 JSON 存在 `dataDir/<id>/` 下，写入用 `.part` + `rename` 原子替换。

### 3.4 运行时沙箱（`internal/plugin/host.go` + `moejs/webapi`）

插件运行时**默认什么都够不着**，只有：

- JavaScript 标准库、定时器、`fetch` 及其相关、`URL`、`console`
- `host` 全局对象

`host` 暴露的能力（按需授权）：

| 能力 | 说明 |
| --- | --- |
| `host.platform` / `host.arch` | 如 `darwin` / `arm64` |
| `host.dir` / `host.dataDir` | 插件目录 / 数据目录 |
| `host.storage.get/set/remove` | 跨会话持久化的 JSON 值 |
| `host.setting(key)` | 用户填写的设置项 |
| `host.t(text)` / `host.language()` | 从 `locales/` 取翻译 / 当前语言（`en`/`zh-CN`） |
| `host.removeDataDir(name)` | 删除数据目录内子目录 |
| `host.crypto.md5` / `aesEcbEncrypt` | 兼容只认 MD5/AES-ECB 的服务 |
| `host.openURL(url)` | 仅允许 http/https |
| `host.signInPrompt({qr, text})` | 扫码登录时显示二维码与提示 |
| `host.waitForRedirect({port, path, timeout, page})` | 本地 `127.0.0.1` 监听 OAuth 回调（需 network） |
| `host.webSignIn({url, cookiesOf, until, userAgent})` | 独立窗口走网页登录，拿 Cookie 头（需 network） |
| `host.spawn(command, args)` | 启动外部程序（需 process）。返回 `{pid, write, closeStdin, readLine, wait, kill, errorOutput}` |

### 3.5 两种播放模式

- `"playback": "stream"`：应用自己播放插件 `stream()` 返回的 `{url, type, headers, size, gain, peak}`。`type` 支持 `mp3/flac/ogg/wav/m4a/aac`，支持 DASH 分片流。
- `"playback": "remote"`：插件自己出声（或让外部设备出声），应用只调 `remotePlay/remotePause/remoteSeek/remoteVolume` 并轮询 `remoteState`，可跨设备投放。

### 3.6 代码规模感（用于评估）

- `internal/plugin/plugin.go` ≈ 699 行，`host.go` ≈ 495 行 —— 插件层非常薄，本质是一个**把 JS 函数映射为 Go 接口的适配桥**。
- 应用层 `internal/app/` 有近百个文件，UI 与播放逻辑远大于插件层，印证"插件系统轻量、可扩展"的设计取向。

---

## 4. 插件能达到的自定义程度

### 4.1 可扩展的功能面（导出函数清单）

插件只需要导出想实现的部分，**不导出的功能应用自动隐藏**。完整可导出函数（对应 `music.Source`）：

| 领域 | 导出函数 | 作用 |
| --- | --- | --- |
| **账号** | `signIn` / `signOut` / `account` | 登录、登出、返回 `{id,name,imageUrl,page}`（`page` 是"My Page"自定义页） |
| **设置** | `setSetting({key,value})` | 设置变更回调 |
| **首页/页面** | `home` / `browse({page})` | 返回一个 `Browse` 对象，自定义首页与任意页面 |
| **搜索** | `search({query,kind,offset})` / `suggest({query})` | 搜索 tracks/albums/artists/playlists/shows 与联想 |
| **曲库** | `recent` / `played` / `liked` / `isLiked` / `like` / `likeEpisode` | 最近、已播放、喜欢、喜欢状态、喜欢切换 |
| **专辑/艺人** | `album({id})` / `artist({id})` / `saveAlbum` / `followArtist` / `savedAlbums` | 详情页与收藏/关注 |
| **歌单** | `playlists` / `playlist` / `createPlaylist` / `renamePlaylist` / `deletePlaylist` / `addToPlaylist` / `removeFromPlaylist` / `movePlaylistTrack` / `savePlaylist` | 完整歌单 CRUD |
| **播客** | `shows` / `show` / `subscribeShow` | 订阅与单集列表 |
| **电台** | `stations` / `stationNext` | 无限电台 |
| **评论** | `comments` / `likeComment` / `postComment` | 评论列表、点赞、发表 |
| **歌词** | `lyrics({id})` | 返回 `{lrc, translation}` 或逐词计时的 `{lines:[{words}]}` |
| **流播放** | `stream({id,quality})` | 返回音频地址与类型 |
| **远程播放** | `remotePlay/remotePause/remoteResume/remoteSeek/remoteVolume/remoteState/remoteDevices/remoteUse` | 跨设备控制 |

### 4.2 可以让插件完全接管的部分

- **整个 Home 页**：`home()` 返回 `Browse`，插件想放什么板块就放什么板块。
- **任意自定义页面**：`browse({page})` + `navigation` 里的 `{"title":"...","page":"..."}` 在侧边栏加自己的入口。例如 `demo-plugin` 的 "Discover" 页。
- **账号个人主页**：`account().page` 指向一个 `browse` 页，账号菜单以 "My Page" 打开。
- **播客发布者主页**：`show.publisherPage` 指向发布者的 `browse` 页。

### 4.3 富内容模型（`Browse` / `Section`，`internal/music/music.go`）

一个 `Browse` = `{title, subtitle, imageUrl, description, sections}`：

- 有 `imageUrl`（如头像）→ 页面头部**圆形大图**（像艺人页）。
- `description` → 标题下方逐行说明。

`Section` 支持混合多种内容，**按字段顺序渲染**：`tracks / albums / artists / playlists / shows / stations / links`，并可附带：

- `morePage`：更多页的 browse id
- `empty`：空态文案
- `pageTitle` / `subtitle`：某板块首个 tracks 板块会成为"今日歌曲卡"，点击展开整页

`Link` = `{title, subtitle, imageUrl, page}` —— 让插件能在任何板块放"跳到另一个自定义页"的入口。

**图片尺寸占位**：`imageUrl` 可含 `{size}`（如 `?param={size}y{size}`），应用会自动填入实际显示像素（列表 40、Now Playing 600），也可用 `%7Bsize%7D`。这要求 `minAppVersion ≥ 0.1.20`。

### 4.4 设置项自定义（`Setting`）

- 文本（默认）
- `password`：掩码输入，需显式"保存更改"
- `boolean`：开关，保存 `"true"/"false"`
- `select`：下拉，保存 option 的 `value`（显示 `label`）
- 支持 `help`（帮助文案）与 `link`（去获取该值的链接）

### 4.5 多语言

- `locales/<语言>.json`（如 `locales/zh-CN.json`）映射"英文原文 → 译文"。
- 应用自动翻译插件的 `name`、设置 `label/help`、select 的 `label`、`navigation` 的 `title`。
- 插件自己输出的文字用 `host.t(text)`，用 `host.language()` 取当前语言；切换语言时相关页面会重新加载。

### 4.6 自定义程度的边界

- **不能改应用 UI 主题/布局/组件样式**——插件只能产出"数据模型"（Track/Album/Browse…），由应用统一渲染。这保证了视觉一致性与性能。
- **不能随意访问网络/进程/文件**——受 `permissions` 与用户授权约束（见第 6 节）。
- 灵活性集中在**内容、页面、导航、设置、登录、播放方式**这六个维度。

---

## 5. 插件开发结构

### 5.1 目录结构

最小形态：

```
my-plugin/
├── plugin.json          # 必需：清单
└── index.js             # 必需：入口（或 index.ts）
```

完整形态（参考 `examples/demo-plugin/`）：

```
demo-plugin/
├── plugin.json          # 清单：id/name/version/main/playback/permissions/settings/navigation
├── index.js             # 导出各功能函数
├── locales/
│   └── zh-CN.json       # 简体中文翻译
└── tone.mp3             # 插件自带的资源（示例中用于本地播放）
```

### 5.2 `plugin.json` 字段

```json
{
  "id": "example",                 // 唯一 id，决定数据目录；不得含 ../ 等越界
  "name": "Example",               // 显示名
  "version": "1.0.0",
  "minAppVersion": "0.1.8",        // 兼容的最旧应用版本（可选）
  "main": "index.js",              // 入口，默认 index.js；也支持 .ts
  "playback": "stream",            // stream | remote，默认 stream
  "permissions": { "network": ["api.example.com"] },
  "requestHeaders": [ ... ],       // 可选：图片/音频请求头
  "settings": [
    { "key": "apiKey", "label": "API Key", "help": "From your account page",
      "link": "https://example.com/keys" }
  ],
  "navigation": [
    { "builtin": "home" },
    { "title": "Charts", "page": "charts", "icon": "chart" },
    { "title": "Stations", "builtin": "stations" }
  ]
}
```

- `navigation` 决定侧边栏：`{"builtin":"home|liked|savedAlbums|stations|shows"}` 打开应用内置页；`{"title","page","icon"}` 打开插件自定义页。**不写 `navigation` 时**，应用自动为插件"支持的所有内置页"生成入口。
- 可用 `icon`：`home / note / album / artist / playlist / radio / podcast / chart / calendar / heart / search / star`。

### 5.3 入口代码约定

```js
// 每个导出 = 一项能力；参数是单个对象；可返回 Promise。
export async function search({ query, kind, offset }) {
  const res = await fetch(`https://api.example.com/search?q=${encodeURIComponent(query)}&type=${kind}&offset=${offset}`, {
    headers: { authorization: `Bearer ${host.setting("apiKey")}` },
  });
  return { tracks: (await res.json()).items.map(toTrack), more: false };
}

export function stream({ id, quality }) {
  return { url: `https://api.example.com/audio/${id}.mp3`, type: "mp3" };
}
```

- **统一签名**：`fn({ ...params }) => value | Promise`。
- **错误协议**：`const e = new Error(msg); e.code = "signIn"|"setup"|"unavailable"|"unsupported"; throw e`。
- **状态持久化**：用 `host.storage.get/set/remove`（代替自己写文件）。
- **本地资源**：`stream()` 可用 `file://${host.dir}/tone.mp3` 读取插件目录内的文件。

### 5.4 开发、调试与安装

- 复制 `examples/demo-plugin` 作为起点——它用假数据覆盖了**所有可导出函数**。
- 无需构建步骤，**同一份代码在各平台通用**。
- 应用到 `Settings > Plugins`：
  - `+` 菜单：从 GitHub 仓库安装 / 从文件夹 / 从 zip / 打开插件文件夹
  - 每个插件 `⋯` 菜单：显示所在文件夹 / 移除（移入废纸篓）
- 开发模式下 `mygo dir` 指向的插件目录即生效；`mygo dev` 使用 `mygo-music-dev://` scheme。

### 5.5 发布

- 推到**公开 GitHub 仓库**，`plugin.json` 在根目录。
- 发布取"最新 release：优先平台专属 `.zip`（如 `plugin-darwin-arm64.zip`），否则通用 zip，否则源码"；无 release 则取默认分支最新 commit。
- 新 tag / commit 即新版本，会在设置里显示"更新"；**要求更多权限的更新会再次征询用户**。
- 加上 topic `mygo-music-plugin` 即出现在[插件页](https://mygo-music.egoist.dev/plugins)。
- 安装按钮链接：`mygo-music://install-plugin?repo=owner/repo`。

---

## 6. 安全模型与权限

插件默认**无特权**，能力需要显式声明并由用户授权：

| 权限 | 声明 | 效果 |
| --- | --- | --- |
| **network** | `"network": ["api.example.com", "*.example.com"]` 或 `["*"]` | 允许 `fetch` 访问的 host。未声明则 `fetch` 什么都访问不到；`*.x` 匹配子域 |
| **process** | `"process": ["bin/helper-*", "ffmpeg"]` 或 `true` | 允许 `host.spawn` 启动的程序。路径只匹配路径、名字只匹配名字，`*` 不跨目录。需用户在设置里"允许"，且会明确警告（程序能做用户能做的一切） |
| **requestHeaders** | `[{hosts, kinds:["image","audio"], headers:{cookie:"music-token={storage:token}"}}]` | 应用替插件请求图片/音频时携带的请求头，支持 `{setting:key}` 与 `{storage:key}` 插值，仅限已授权的 host |

其它安全措施：

- `id` 与 `main` 必须留在插件目录内，防止读取别的插件的设置或执行目录外代码。
- `removeDataDir` 禁止删除自身数据根目录。
- `openURL` 仅允许 http/https。
- `webSignIn` 要求 https，且 `cookiesOf` 必须在 network 权限内。
- 内存上限 256MB，超限重启；卡死自动重启。
- 插件启动的程序随插件结束而结束。

---

## 7. 示例与发布流程

### 7.1 官方示例 `examples/demo-plugin`

一个"把所有能力都用假数据演示一遍"的插件，涵盖：

- 账号：`signIn/signOut/account/setSetting`
- 首页与自定义页：`home` + `browse("discover")`
- 搜索与联想：`search/suggest`
- 曲库：`recent/played/liked/isLiked/like/likeEpisode`
- 专辑/艺人：`album/artist/saveAlbum/followArtist/savedAlbums`
- 歌单 CRUD、播客订阅、电台、评论、歌词（lrc 与逐词两种）、`stream` 与 `remote*`
- 完整的 `locales/zh-CN.json`

**它是理解"一个插件最多能做到什么"的最佳入口**，复制即可作为新插件骨架。

### 7.2 构建（应用本体）

```bash
go tool mygo dev      # 开发运行
go tool mygo build    # 打包到 build/
go test ./internal/... # 测试
```

### 7.3 关键设计取舍（值得借鉴）

1. **接口即契约**：`music.Source` 是唯一扩展点，插件是它的 JS 实现，新增能力 = 在接口加方法 + 在 SDK 加 host 函数。
2. **数据驱动而非代码驱动 UI**：插件只返回数据模型，渲染完全由应用掌控 → 风格统一、性能可控、插件无法破坏 UI。
3. **可缺省能力**：导出即拥有，未导出即隐藏，插件可以从"只做搜索"渐进到"全功能"。
4. **隔离 + 授权**：每插件独立 V8、按需权限、卡死重启、内存上限，兼顾安全与健壮。

---

## 附录：关键文件索引

| 路径 | 内容 |
| --- | --- |
| `README.md` | 插件能力总表、host 能力、发布方式（本文主要参考） |
| `internal/plugin/plugin.go` | 插件加载、运行时、调用桥、超时/内存/卡死处理 |
| `internal/plugin/host.go` | `host` 全局实现：storage/crypto/spawn/webSignIn/waitForRedirect |
| `internal/music/music.go` | `Source` 接口、`Info/Browse/Section/Track/...` 数据模型、错误类型 |
| `internal/app/ui_kit.go` | 调色板、主题注入、按钮与滑块等 UI 基件 |
| `internal/app/ui_main.go` | 侧边栏 + 内容区 + 浮动栏的整体布局 |
| `internal/app/ui_stage_styles.go` | 歌词舞台三种风格与火花动画 |
| `internal/app/ui_nowplaying.go` | Now Playing 的开合弹簧与动画 |
| `examples/demo-plugin/` | 官方全功能示例插件 |
| `website/src/styles.css` / `theme.tsx` | 官网（品牌层）暖纸 + 朱红视觉与明暗主题 |
| `mygo.config.ts` | 应用标识、版本、图标、更新源 |

---

*本文档由源码静态阅读整理，未执行或修改目标程序。文中代码片段用于说明，实际以仓库最新代码为准。*
