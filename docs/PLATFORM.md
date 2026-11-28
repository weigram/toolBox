# toolBox 平台架构设计与迁移方案

> 分支：`platform`
> 目标：把 chatBox（现在是 toolBox 的一个插件）从"单一聚合浏览器"改造成一个**可插件化、支持大程度页面自定义的 Platform**：
> - 现有 chatBox 能力（web 聊天聚合 + Dock 栏 + 网页）作为一个**可插拔插件**；
> - 左侧改为**不同插件的入口**；
> - chatBox 的 Dock 栏收进 chatBox 插件内部，成为它自己的会话列表；
> - 插件支持 **JS/TS（内嵌 V8/goja）**，大程度自定义页面（类似 mygo-music 的 `Browse` 模型）。

本文档是设计与迁移蓝图，配套骨架代码见仓库同分支：

| 文件 | 作用 |
| --- | --- |
| `plugin/plugin.go` | 插件接口 `Plugin`、插件元信息 `Manifest`、页面模型 `Page`，以及注册表 `Registry` |
| `plugin/runtime_js.go` | JS 插件运行时（goja）：加载 `plugin.json` + `index.js`，把导出函数桥接到 `Plugin` 接口 |
| `plugin/node.go` | JS 运行时向插件暴露的 `host` 全局（storage、setting、fetch、log 等） |
| `app/pluginshell.go` | 平台外壳：左侧**插件栏**（插件入口）+ 插件内容区 + 顶部插件页签 |
| `plugin/builtin/chatbox/` | 内置 chatBox 插件（原 chatBox 逻辑：会话列表 Dock + WebView） |
| `plugins/hello/` | 示例 JS 插件（演示页面自定义能力） |
| `docs/PLUGIN_GUIDE.md` | 插件开发者指南（开发结构、API、发布） |

> **本轮交付**：架构设计 + 可编译的骨架代码。现有 `app.go` / `view.go` / `model.go`
> 的可用逻辑**先不删除**，以"内置插件适配层"的方式逐步接入，保证每一步都可构建、可回退。

---

## 1. 为什么要改：现状与问题

现状（改前）：

```
main.go → app(app.go)
  ├─ store  : chats.json（Chat[] = 名字/URL/图标/CSS/JS/代理/隔离…）
  ├─ views  : map[chatID]*WebView
  ├─ dock() : 左侧 48px Dock 栏，列出固定/打开的聊天
  └─ content: 当前聊天的 WebView
```

问题：**所有能力写死在一个应用里**。左侧 Dock 栏 = "聊天列表"，没法承载"非聊天"的东西
（例如音乐、笔记、自定义数据页），也没法让第三方扩展。这正是 mygo-music 用插件解决的问题。

目标（改后）：

```
main.go → platform(app)
  ├─ registry : 插件注册表（内置 chatbox + 若干 JS 插件）
  ├─ rail     : 左侧插件栏（每个插件一个图标入口）
  ├─ shell    : 顶部插件页签 + 插件内容区
  └─ 激活的插件 .View(ctx) → 该插件自己渲染一切
        ├─ chatbox 插件：内部自带会话 Dock 栏 + WebView（原 Dock 搬进插件）
        └─ hello 插件 ：渲染插件自定义的 Page（Browse/Section 卡片流）
```

关键思想（对齐 mygo-music）：

- **平台只负责"壳"**：左侧插件入口、页签、内容区、设置、通用服务（log、storage、fetch 代理、i18n）。
- **插件负责"一切里子"**：自己的页面、自己的数据、自己的导航与交互。
- **页面数据驱动**：插件返回一个平台定义好的 `Page` 模型，平台统一渲染 —— 既保证视觉一致，
  又让插件"大程度自定义内容"（可以放列表、卡片、表单、自定义视图）。

---

## 2. 核心抽象

### 2.1 Plugin 接口（Go 侧契约）

所有插件（内置 Go 插件、JS 插件）都实现同一个接口：

```go
// plugin/plugin.go
type Plugin interface {
    // Info 是插件的静态信息（id/name/version/icon/描述/权限）。
    Info() Manifest
    // View 渲染插件的整个内容区。平台把 *Host 交给它，它从中取窗口、服务与自身状态。
    View(ctx *ui.Context, h *Host) ui.Element
    // Dispose 在插件被停用/卸载时调用，释放 WebView、定时器、连接等。
    Dispose()
}

type Manifest struct {
    ID          string   `json:"id"`
    Name        string   `json:"name"`
    Version     string   `json:"version"`
    Description string   `json:"description,omitempty"`
    Icon        string   `json:"icon,omitempty"` // 内置 SVG 名，或插件目录里的图片文件名
    Kind        string   `json:"kind"`           // "builtin" | "js"
    MinAppVersion string `json:"minAppVersion,omitempty"`
    Permissions Permissions `json:"permissions,omitempty"`
}
```

> 说明：`ui.Element` / `ui.Context` 来自 mygo 的 `ui` 包。平台与插件共享这套原生 UI 词表，
> 所以插件（尤其 JS 插件）不直接产出控件，而是产出**平台 Page 模型**，由 `Host` 统一渲染
> （见 2.3）。内置 Go 插件可以直接用 `ui` 原生绘制（chatbox 就是这么做的）。

### 2.2 Host（平台交给插件的服务）

```go
type Host struct {
    Win      *mygo.Window          // 窗口（WebView、对话框要用）
    DataDir  string                // 该插件专属的数据目录
    Settings map[string]string     // 用户在设置里填的值
    Storage  KV                    // 跨会话持久化（JSON 值）
    Lang     func() string         // en / zh-CN
    T        func(string) string   // 翻译
    Log      func(args ...any)
    Invalidate func()              // 请求重绘
    Navigate func(page string, params map[string]any) // 打开插件内的某页
}
```

### 2.3 页面模型（大程度页面自定义的关键）

借鉴 mygo-music 的 `Browse` / `Section`。插件（含 JS 插件）返回 `Page`，平台渲染：

```go
type Page struct {
    Title       string
    Subtitle    string
    ImageURL    string   // 有则头部圆形大图
    Description string
    Sections    []Section
    // Custom：插件自绘钩子（仅内置 Go 插件用），给了就优先于 Sections。
}

type Section struct {
    Title   string
    Tracks  ...  // 各类条目：卡片、列表、链接等
    Cards   []Card
    List    []ListItem
    Form    []Field
    Links   []Link
    Empty   string
}
```

- 平台负责把 `Section` 渲染成统一的卡片网格 / 列表 / 表单（复用现有 `view.go` 的排版思路）。
- 插件通过 `navigation` 声明自己的侧栏入口（等价于 mygo-music 的 `navigation`）。
- JS 插件：`export function home()` / `export function browse({page})` → 返回上述 `Page` 的 JSON。

### 2.4 注册表与发现

```go
type Registry struct { ... }
func (r *Registry) RegisterBuiltin(p Plugin)      // 内置插件（编译进应用）
func (r *Registry) DiscoverJS(dir string, dataDir string, host *HostFactory) // 扫描插件目录
func (r *Registry) All() []Plugin
func (r *Registry) Get(id string) Plugin
```

- 内置插件：`chatbox`（Go 实现，直接绘制）。
- JS 插件：`plugins/<id>/plugin.json + index.js`，目录来自用户数据目录 `plugins/`。
  加载失败只记日志，不影响其它插件（与 mygo-music 的 `Discover` 一致）。

---

## 3. 页面自定义能力的两个层次

| 层次 | 谁能用 | 能力 | 实现 |
| --- | --- | --- | --- |
| **A. 数据驱动页** | JS 插件、内置插件 | 返回 `Page`/`Section`，平台渲染卡片流、列表、表单、外链页；可自定义 Home 与任意子页 | `Host.RenderPage(page)` |
| **B. 自绘页** | 内置 Go 插件（及未来可信 JS 的 native view） | 直接用 `ui` 画任意控件；可嵌 `ui.WebView` | `Plugin.View` 直接返回 `ui.Element` |

chatBox 插件走 **B**（它要嵌 WebView、要自己画会话 Dock）；普通内容插件走 **A**。
两层共存，平台对 `A` 保证风格统一，对 `B` 保留最大自由度 —— 这就是"大程度自定义"的含义。

---

## 4. chatBox 作为插件的迁移

### 4.1 归属变化

| 能力 | 改前 | 改后 |
| --- | --- | --- |
| 左侧 48px Dock 栏（聊天列表） | 平台级 `app.dock()` | **chatBox 插件内部**的"会话列表"（`dockInside`） |
| WebView（网页） | 平台 `content()` | chatBox 插件内部 |
| chats.json | 平台 `Store` | chatBox 插件的**私有 storage**（迁移一次） |
| CSS/JS 注入、代理、隔离会话、图标 | 平台逻辑 | chatBox 插件内部逻辑（代码基本不动，只是换个宿主） |
| 设置（快捷键、地址栏…） | 平台设置 | 平台设置保留通用项；聊天相关项移入 chatBox 插件设置 |

### 4.2 左侧插件栏 vs 插件内会话栏

改后有两级左侧竖排：

```
┌──┬─────────────┬────────────────────────────┐
│  │  会话 Dock   │                            │
│插│  (chatbox    │   chatbox 插件的 WebView    │
│件│   插件内部)  │                            │
│栏│              │                            │
│48│     48       │                            │
└──┴─────────────┴────────────────────────────┘
 ^   ^
 |   └─ 原 Dock 栏：现在属于 chatbox 插件，只有 chatbox 激活时出现
 └─ 新：插件入口栏，每个插件一个图标（chatbox、hello、…）
```

- **插件栏（平台级，常驻）**：click → 切换激活插件。
- **会话 Dock（chatbox 插件内部）**：只有 chatbox 激活时显示，行为与现在的 Dock 完全一致
  （固定/打开、拖拽排序、右键菜单、置顶）。

### 4.3 迁移步骤（保证每步可构建）

1. **抽接口**：新增 `plugin` 包（接口 + 注册表 + 页面模型 + JS 运行时）。平台暂时还跑旧路径。
2. **包一层**：把现有 `app` 的能力封装成 `plugin/builtin/chatbox`，`Plugin.View` 内部调用现有的
   `dock()` + `content()` 逻辑（先用组合而不是重写）。
3. **换壳**：`app.view` 改为渲染"插件栏 + 激活插件的 `View`"。chatbox 成为默认激活插件。
4. **内移**：把 `dock()` 从平台左栏移进 chatbox 插件内容区（见 4.2 两级布局）。
5. **数据迁移**：`chats.json` → `pluginsData/chatbox/storage.json`（首次读取时迁移并标记 schema）。
6. **清理**：移除平台上不再需要的聊天专属字段（`Chat.Proxy` 等仍留在插件模型内）。

> 骨架代码已经完成步骤 1，并为步骤 2、3 提供可直接接线的桩（`chatbox` 插件的 `View`
> 目前用占位渲染，注释里标了"接现有 dock/content 的位置"）。

---

## 5. JS/TS 插件运行时（goja）

- **运行时**：`github.com/dop251/goja`（纯 Go 的 ES5.1+ V8 语义实现，mygo-music 用的 moejs 也是它）。
  已验证在本仓库可下载、可运行（见提交说明）。
- **TS**：骨架先支持 JS；TS 用官方 `esbuild`/`tsc` 预编译，或用 goja 附带的方式后续接入
  （与 mygo-music 一样，插件作者可提交预编译产物）。
- **沙箱**：每个插件一个 `goja.Runtime`；`host` 注入 `storage`/`setting`/`fetch`/`log`/`t`；
  `fetch` 受 `permissions.network` 限制（骨架先留白名单接口）。
- **调用桥**：`Plugin.can(name)` 由编译期探测 `Object.keys(exports)`；`call(name, params)` 在
  运行时的 goroutine 上执行，带超时与 panic 恢复（对齐 mygo-music 的 `ask`）。

---

## 6. 目录结构（改后）

```
chatBox/
├── main.go                 # 启动 platform
├── app/                    # 平台外壳（原 app.go/model.go/view.go 的通用部分迁入）
│   ├── platform.go         # 启动、窗口、插件切换
│   ├── pluginshell.go      # 左侧插件栏 + 页签 + 内容区
│   ├── settings.go         # 平台设置（通用）
│   └── ...
├── plugin/                 # 插件框架
│   ├── plugin.go           # Plugin 接口 / Manifest / Page 模型 / Registry
│   ├── runtime_js.go       # JS 运行时（goja）
│   ├── node.go             # host 全局
│   ├── page_render.go      # Page → ui 渲染（数据驱动页）
│   └── builtin/chatbox/    # 内置 chatbox 插件
│       ├── chatbox.go      # Plugin 实现（会话 Dock + WebView）
│       ├── store.go        # 会话数据（迁自 chats.json）
│       └── ...
├── plugins/                # 用户 JS 插件（运行时扫描，或内置示例）
│   └── hello/
│       ├── plugin.json
│       └── index.js
└── docs/
    ├── PLATFORM.md         # 本文档
    └── PLUGIN_GUIDE.md     # 插件开发指南
```

> 注：为降低本轮改动风险，骨架**不移动**现有 `app.go` 等文件，而是新增 `plugin/` 与
> `pluginshell` 相关文件，用最小接线把它跑起来；文件搬迁在后续步骤做。

---

## 7. 页面自定义能到什么程度（对照 mygo-music）

| 能力 | mygo-music | 本 Platform（目标） |
| --- | --- | --- |
| 自定义 Home | ✅ `home()` | ✅ `Page`/`Custom` |
| 任意子页 | ✅ `browse(page)` | ✅ `browse(page, params)` |
| 侧栏入口 | ✅ `navigation` | ✅ `Manifest.Nav` |
| 卡片/列表/外链 | ✅ Section | ✅ Section(Cards/List/Links) |
| 表单/设置 | ✅ Setting | ✅ Setting + Field |
| 多语言 | ✅ locales | ✅ locales |
| 内嵌网页 | ❌（音乐播放器） | ✅（chatbox 就是例子，插件可嵌 WebView） |
| 自绘原生 UI | ❌（只能数据） | ✅ 内置插件可用 `ui` 直接画（更强） |

结论：本 Platform 在"页面自定义"上**至少对齐 mygo-music 的数据驱动能力**，并通过
"内置插件可自绘"获得**更强**的表达力（chatbox 的 WebView + 会话 Dock 就是证明）。

---

## 8. 风险与取舍

1. **goja 是 ES5.1 语义为主**：TS/现代语法需转译；骨架先支持 ES5 友好写法。
2. **性能**：JS 运行时按需启动、超时重启（对齐 mygo-music 的 `callTimeout`/`stuckAfter`）。
3. **迁移平滑**：chats.json 必须无损迁移；保留回退开关（`CHATBOX_PLATFORM=0` 走旧路径）。
4. **WebView 归属**：WebView 生命周期从"平台"移到"插件"，需要插件管理 destroy —— 已在 `Dispose` 约定。
5. **打包**：JS 插件默认放用户数据目录，随包示例放 `plugins/` 并复制到数据目录首个运行。

---

## 9. 已实现清单

三个诉求均已落地（`go build` / `go vet` / `go test` 全绿，`mygo build` 打包通过）：

- [x] **平台左侧 = 插件入口**：`platform.rail` 左侧 56px 插件栏，每个插件一个图标，
      激活项高亮；栏底是"插件管理 ▦"与"设置 ⚙"。
- [x] **chatBox 作为可插拔插件**：`chatboxPlugin` 实现 `plugin.Plugin` 注册进 `Registry`；
      可通过插件管理器 **移除**（本轮移除内置 chatBox 只对当前会话隐藏；JS 插件移除即删除目录），
      也可 **从文件夹安装** 新 JS 插件（`platform.installFromFolder`），装完即出现在左侧栏。
- [x] **chatBox 的 Dock 内移到插件内部**：会话 Dock 现在由 `chatboxPlugin.dock` 自己绘制
      （不再调用平台的 `app.dock`），位于 chatBox 插件的**内容区内部**，与平台的插件栏是两级竖排；
      Dock 底部新增"＋ 新增聊天"，设置齿轮只保留在平台插件栏（不再重复）。
- [x] **大程度页面自定义**：JS 插件返回 `Page`/`Section`（卡片/列表/外链），平台 `RenderPage`
      统一渲染；`plugins/hello` 示例已在真实窗口渲染出标题、描述与卡片。
- [x] `plugin` 包：`Plugin` 接口 / `Manifest` / `Host` / `Page` 模型 / `KV` / `Registry`（含 `Remove`）
- [x] `plugin/jsruntime.go`：goja 运行时（加载、探测导出、host 注入、超时+panic 恢复）
- [x] `plugin/page_render.go`：`Page` → `ui` 渲染
- [x] `plugin/builtin` 内建 chatBox 通过 `chatbox_plugin.go`（`package main`，复用既有 app 状态）
- [x] 示例插件经 `go:embed` 打包，首次运行 seed 到用户数据目录 `plugins/`
- [x] 回退开关 `CHATBOX_PLATFORM=0` 走旧单窗口路径

后续（未做）：chats.json → 插件私有存储的无损迁移、设置页按插件拆分、TS 编译链、
JS 插件市场/在线安装、WebView 内存上限。

> 关于"移到独立子包"：chatBox 的 WebView、会话与对话框深度耦合现有 `app`（46 个视图测试直接
> 引用 `app` 内部字段）。本轮采取"插件拥有渲染与注册、app 提供服务"的方式实现解耦与可插拔，
> 保留全部既有测试与可用逻辑；把代码物理搬到子包属于纯机械重构，留待后续单独一步。

## 附：插件内的标签栏与 Dock

chatBox 插件的内容区自上而下分三层，都在插件内部由 `chatboxPlugin` 绘制：

1. **标签栏**（`chatboxPlugin.tabs` → 原 `app.titleBar`）：打开的聊天作为浏览器式标签，
   带 × 关闭与 ＋ 新增，右侧是窗口置顶钉。
2. **会话 Dock**（`chatboxPlugin.dock`）：左侧 48px 聊天列表（固定/打开、拖拽、右键），底部 ＋。
3. **页面区**（`chatboxPlugin.page` → 原生 WebView）。

平台只保留最左 56px **插件栏** 与设置/插件管理，不再绘制标签栏或聊天 Dock —— 它们已随 chatBox 进入插件。

## 附：插件启用与插件设置

- **启用/停用**：插件管理器（左侧栏 ▦）每个插件都有开关；状态存 `pluginsEnabled.json`。
  停用的插件不出现在左侧插件栏，也不是当前插件；重新启用即回归。默认全部启用。
- **插件设置按钮**：插件在 `plugin.json` 里声明 `settings`（key/label/help/type/options），
  启用后其管理行出现 **⚙ 设置** 按钮，点开是该插件自己的设置页，字段按 `type`
  （text / password / boolean / select）渲染。
- **取值落地**：保存写入该插件私有存储（`pluginsData/<id>/storage.json`）；JS 插件经
  `host.setting(key)` 读取；导出 `setSetting` 的 JS 插件还会收到变更通知。
- 示例：`plugins/hello` 声明了 `greeting`，启用后即有设置齿轮，改完保存回首页标题。

> 配色区分：左侧两级竖排要有层次——**插件栏**（最左 56px）用 `Theme.Surface`（浅色 #f4f4f5 / 深色 #27272a），
> **chatBox 的会话 Dock**（其右 48px）用更淡的 `dockSurface`（浅色 #fbfbfc，几乎是页面白；深色 #1b1b1e，比插件栏更深），
> 两者一眼可分。见 `widgets.go: dockSurface` 与 `chatbox_plugin.go: dock`。

## 附：chatBox 已是独立插件包

chat 的全部逻辑（会话 Store、Dock、标签栏、WebView、编辑器、图标、注入、代理、页面右键菜单等）
已从 `package main` 迁出，成为独立包 **`plugin/builtin/chatbox`**：

```
plugin/builtin/chatbox/   (~4500 行)
  chatbox.go    Options{Win,DataDir,Version,Toast,Invalidate} / New() / Chatbox / Info()/View()/Dispose()
  model.go      Chat / Store / draft / builtinChats（原 model.go）
  ui.go         dock / dockItem / titleBar / tabItem / toolbar / content / viewOf
  actions.go    activate / openView / sessionOf / closeChat / delete / 菜单 / 编辑器 / 注入 / 缩放
  views.go      library / editor / avatar
  widgets.go    chat 图标 + dockSurface / hoverWash / chip / iconChip / pageButton …
  icons.go inject.go meta.go proxy.go pagemenus.go settings.go export.go
main（平台壳，~2400 行）
  app.go platform.go settings.go view.go(仅平台设置/快捷键) widgets.go(平台图标) recorder.go debug.go
```

依赖方向单向：`main` → `plugin/builtin/chatbox` → `plugin`，无循环。
平台通过 `chatbox.Options` 把窗口、数据目录、toast、重绘注入插件；插件自持全部会话状态。
`go build` / `go vet` / `go test ./...`（49 测试，0 删除）/ `mygo build` 全部通过，界面零回归。
