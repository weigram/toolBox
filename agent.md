# toolBox 平台化改造 · 对话提炼（agent.md）

> 把「把 chatBox 改造成可插拔的 toolBox 平台」这一整段会话提炼成交接文档：
> 目标、架构、插件系统、应用启动器（Web / CLI）、UI 规范、日志、图标、
> 签名授权、踩坑与验证方式。新人 / 新会话读它即可接着干。
>
> 仓库：`myChatBox`（Go module 名为 `toolbox`）。纯 Go + mygo，原生 UI，无 cgo。
> 注意：本机 Go 工具链需 `GOROOT=/opt/homebrew/Cellar/go/1.27.3/libexec`
> （`/usr/local/go` 是空壳），`GOPROXY=https://goproxy.cn,direct`，`GOFLAGS=-mod=mod`。

---

## 1. 总目标

把原来的「chatBox（网页版 AI 聊天聚合器）」重构成一个**可插件化平台 toolBox**：

- 软件改名 **toolBox**；**chatBox 能力本身变成一个可插拔的插件**。
- 左侧 = **插件栏（rail）**，每个插件一个入口图标；点开在右侧内容区运行。
- 插件系统参考 **mygo-music**：插件是目录 + `plugin.json` + 入口，图标用目录里 `plugin.*` 图片，SVG 优先。
- 支持**大程度页面自定义**（数据驱动 Page 模型 或 内置 Go 插件自绘原生 UI）。
- 能把**本地应用**像插件一样加进来、在 toolBox 内运行：Web 应用用 WebView 内嵌，CLI 用内嵌终端。
  （原生 GUI `.app` 窗口捕获「视觉嵌入」那套已**按需求移除**，见 §6 末尾说明。）

---

## 2. 关键架构决策

| 决策 | 结论 | 原因 / 备注 |
|---|---|---|
| Go module | `chatbox` → `toolbox` | 全仓 import 改 `toolbox/...`；package 名 `chatbox`（Go 包）保留 |
| 插件契约 | `plugin.Plugin{ Info()/View()/Dispose() }` + 可选接口 | 可选：`TabbedPlugin`（自己的标签栏）、`DirPlugin`（目录图标） |
| 插件类型 | **内置 Go 插件** + **JS 插件（goja）** 两类 | JS 用 `github.com/dop251/goja`，每插件一个运行时 |
| 数据驱动页 | `Page/Section/Card/List/Link` 模型，`RenderPage` 统一渲染 | 对齐 mygo-music 的 Browse/Section |
| chatBox 归属 | 从 `package main` 抽成独立包 **`plugins/chatBox`** | 真正的独立插件；平台只保留窗口/设置/rail |
| 应用启动器 | `plugins/launcher`：**每个 app 是一个独立插件** | 加一个 app = 左侧多一个入口，不是「一个 Apps 插件里放列表」 |
| 应用运行方式 | Web 应用→WebView；命令→内嵌终端 | GUI `.app` 窗口捕获嵌入已**移除** |
| 签名 | 自签名固定身份 `toolBox Self-Signed` | ad-hoc 每次构建 cdhash 变→TCC 授权失效；固定证书 DR 稳定 |

---

## 3. 文件结构（平台 + 插件）

```
myChatBox/ (module toolbox)
├── main.go                # 启动；installLogSink()；SetName("toolBox")
├── app.go                 # 平台壳：app 结构、start()、window、newChatbox/newLauncher/newComposeManage、数据目录迁移
├── platform.go            # 平台：插件注册表、左侧 rail、插件切换、插件管理/设置弹窗、激活 tab 栏
├── plugin/                # 插件框架
│   ├── plugin.go          # Plugin/Manifest/Host/KV/Registry/Page 模型/TabbedPlugin/DirPlugin
│   ├── jsruntime.go       # goja JS 运行时（LoadJS、导出探测、host 注入、超时/panic）
│   ├── host_exec.go       # host.exec/fs/dialog（进程/文件/对话框，权限门控）
│   └── page_render.go     # Page → ui 渲染
├── pluginicons.go         # 插件图标：插件目录 plugin.svg/.png/.jpeg…，SVG 优先；内置嵌副本
├── logs.go                # 应用内日志环形缓冲（按平台/插件分组）+ 日志弹窗
├── launchermanager.go     # 「应用」管理弹窗：添加 Web 应用/命令（选程序/目录/写命令）
├── plugins_embed.go       # copyTree（安装插件用）；应用不再内置示例插件
├── plugins/
│   ├── chatBox/           # 内置 Go 插件：聊天聚合（原 chatBox 全部逻辑）+ plugin.svg 图标
│   ├── launcher/          # 内置 Go 插件：应用启动器（见 §6）
│   │   ├── launcher.go     # Manager（store+runtime：webview/进程）+ AppPlugin 见 appplugin.go
│   │   ├── appplugin.go    # 一个 app 一个插件：web→WebView，command→内嵌终端
│   │   ├── model.go        # App/Store（apps.json）

├── scripts/sign-selfsigned.sh   # 自签名证书 + 固定签名打包（make sign）
├── logs.go / appicon.go / widgets.go / view.go / settings.go / recorder.go
└── Makefile               # build / sign / watch / test …
```

平台接线要点：
- `newPlatform(a)`：先 `register(chatBox)`、再把 launcher 的每个 AppPlugin 注册、composeManage、然后扫 `plugins/` 加载 JS 插件。
- 内置 chatBox/launcher 的 `Dir()` 返回源码目录，图标经 `go:embed` 内嵌 `plugin.svg`，走同一「目录图标」逻辑。
- 平台 `Host.Log` 统一输出 `plugin <id>: …`，方便日志按插件分组。

---

## 4. 插件系统规格（插件开发者视角）

### 4.1 一个 JS 插件 = 目录
```
my-plugin/
├── plugin.json    # id/name/version/kind(=js)/main(默认 index.js)/minAppVersion/navigation/settings/permissions/icon(可选)
├── index.js       # 导出函数，每个能力一个：home/browse({page})/search/setSetting…
├── plugin.svg     # 插件图标（SVG 优先；也支持 plugin.png/.jpeg/.jpg/.webp/.gif/.ico）
└── locales/zh-CN.json  # 翻译
```

### 4.2 约定（务必遵守）
- **图标**：插件根目录放 `plugin.*`，按 `svg → png → jpeg → jpg → webp → gif → ico` 顺序加载；SVG 用自身颜色渲染（多色图标不被主题染色）。无图标才回退内置 SVG / 首字母。
- **导出即能力**：导出某函数即拥有该能力，未导出则应用隐藏相应入口。参数是单个对象，可返回 Promise。
- **错误**：`throw` 的 error 带 `code=signIn|setup|unavailable|unsupported` 走既定 UI，否则显示 message。
- **host**：`host.setting/t/storage.get|set|remove/log`，另有 `host.exec/fs/dialog`（`permissions.process` 门控 + 用户授权）。
- 插件可声明 `settings`（text/password/boolean/select），平台在「插件管理器」该插件行出现 ⚙，打开插件设置页。

### 4.3 插件管理 UI
- 左侧 rail 底部按钮（自左向右）：**＋ 添加应用 / ▦ 插件 / ▣ 日志 / ⚙ 设置**。
- **插件弹窗**：列出所有插件（图标/名称/类型版本/启用开关/⚙设置/移除/＋安装）。无副标题。
- 安装插件菜单四项：**从 GitHub…（owner/repo 下载 zip）/ 从文件夹… / 从 Zip 文件… / 显示插件文件夹**。
- chatBox 的 ⚙ 打开它自己的「chatBox 设置」（显示地址栏 / 搜索用网址）；平台 ⚙ 打开平台设置（全局快捷键 / 数据目录）。

---

## 5. UI 规范（平台本体）

- **布局**：左侧 rail（宽 48） + 右侧内容区；顶部是**激活插件自己的标签栏**（无标签插件显示等高空白带，**绝不显示别的插件的 tab**）。
- **rail 尺寸**（对齐旧版 edfb4b98）：`railWidth=48`，条目 40，图标 22（插件目录 `plugin.*` 图片优先，其余 SVG/首字母），激活为**纯白小圆环**（非整块色块），hover 半透明白。
- **颜色**：rail 与顶部 tab 带都是 `Theme.Surface`（灰），内容区 `Theme.Background`（白）。深浅色随主题。
- **图标**：软件图标 = `resources/icon.svg`（圆角 tile + 蓝紫渐变 + 白扳手/螺丝刀）；chat 插件图标 = `plugins/chatBox/plugin.svg`（渐变 tile + 白气泡）；设置/日志/插件按钮用用户给定 SVG。
- **应用管理弹窗**（「应用」）：名称 + 类型（Web 应用 / 命令）+ 字段；错误提示随输入变化清除。
- **日志弹窗**：`ui.Segmented` 切换「平台 / 各插件」分组，只显示所选来源的行（等宽深色面板，清空/关闭）。

---

## 6. 应用启动器（Web 应用 / 命令）

### 6.1 形态
- `plugins/launcher` 里加一个 app → 平台把它注册成**独立插件**（id `app-<id>`），左侧多一个图标。
- app 两种运行方式：
  - **Web 应用**：`URL`（http 或本地 .html）→ 内嵌 WebView。
  - **命令（CLI）**：`Program + Args + Dir` → 内嵌终端面板显示 stdout/stderr，可停止/重启；作为子进程内嵌运行，不弹外部窗口。
- 添加 UI（`launchermanager.go`）：名称 + 类型（Web 应用 / 命令）；命令可选程序（文件对话框）/ 目录 / 直接写命令；错误随输入清除。

### 6.2 已移除：原生 GUI `.app` 窗口捕获「视觉嵌入」
曾实现过：Swift 助手 `machelper`（ScreenCaptureKit `list`/`shot`/`act`）+ Go 侧 `capture_*.go` 轮询截图 + CGEvent `postToPid` 输入转发，把 `.app` 窗口画面嵌进内容区并可点击/滚动。
**按需求已全部删除**（`plugins/launcher/machelper/`、`capture_darwin.go`、`capturejson.go` 及其测试、`isGUI`/`captureView`/`forwardInput`、`Makefile`/`watchbuild`/签名脚本里的 `.swift` 与 helper 相关）。

> 若将来要恢复：参考用户提供的 `macos-native-window-capture-implementation.md`（ScreenCaptureKit 流 + IOSurface + Metal，性能更好）。注意 macOS 屏幕录制/辅助功能权限，以及 ad-hoc 签名每次构建 cdhash 变会使 TCC 授权失效（需固定签名，见 §8）。

---

## 7. 踩过的坑（重要）

1. ~~捕获启动死锁~~（捕获功能已移除，此坑作废；保留教训：sync.Mutex 不可重入，持锁时别再 Lock）。
2. **每次构建后屏幕录制授权失效、反复弹窗**：ad-hoc 签名 cdhash 变。→ §8 自签名固定身份，DR 变成 `certificate leaf=H"…"`，重建不变。
3. **codesign errSecInternalComponent / 弹钥匙串密码框**：签名私钥的钥匙串未解锁 / 未授权 codesign。→ 脚本 `prepare_keychain`：`unlock-keychain` + `set-key-partition-list -S apple-tool:,apple:,codesign:` + 加入搜索列表；密码 `toolbox`。
4. **goja JS 插件导出探测**：CommonJS 包裹里脚本自己 `var exports={}` 会遮蔽参数 → wrapper 末尾改为返回 `(Object.keys(module.exports).length?module.exports:exports)`。
5. **插件图标被染黑**：`ui.Icon` 会单色染色；插件目录的多色 SVG 要 `ui.Image(c,svg)`（自身颜色），内置单色 SVG 才用 `ui.Icon`。
6. **不再内置示例插件**：原 `plugins/hello` 已删除；`plugins_embed.go` 只保留 `copyTree`（安装插件用），没有 `go:embed`。
7. **`.app` 不能当命令直接 exec**：`.app` 是目录不是可执行文件。命令类型只应填真正的可执行文件/CLI（GUI `.app` 嵌入功能已移除）。
8. **`_js.go` 文件名后缀**：Go 当 GOOS=js 构建约束会静默排除，JS 运行时文件要叫别的名（如 `jsruntime.go`）。
9. **锁重入、每帧启动失败刷屏**：`ensureRunning` 每帧重试 → 加 `started` 标记，失败不自动重试，点「重启」才重试。
10. **签名与 TCC**：ad-hoc 每次构建 cdhash 变会让屏幕录制等授权失效；用固定自签名证书（§8）让 DR 稳定。

---

## 8. 签名与打包（让授权不失效）

- `scripts/sign-selfsigned.sh`：
  - 首次：`openssl` 生成 codeSigning 自签名证书（p12 必须 `openssl pkcs12 -export -legacy`，否者 `security import` 的 MAC 校验失败）→ 导入专用钥匙串 `~/Library/Keychains/toolbox-signing.keychain-db`（密码 `toolbox`）。
  - 把 `macos.signingIdentity = "toolBox Self-Signed"` 写入 `mygo.json`，之后 `go tool mygo build` 自动用它签 app。
  - 再显式 `codesign --force --deep --sign "toolBox Self-Signed" --keychain <kc>` 重签 **app**。
  - `prepare_keychain` 每次运行：解锁 + `set-key-partition-list`（含 codesign）+ 搜索列表，避免弹密码框。
- 验证成功的标志：`codesign -dv` 显示 `Authority=toolBox Self-Signed`；`codesign -dr -` 的指定要求是 `identifier "app.toolbox.desktop" and certificate leaf = H"73676b…"`（**重建后 hash 不变**）。
- Makefile：`make build`（构建，mygo.json 自动签 app）/ `make sign`（构建 + app + 助手都重签）/ `make watch`（改完自动构建）/ `make test`。
- 自签名仅本机可用；对外分发仍需 Apple Developer ID 公证。

---

## 9. 图标

- 规则：插件图标 = 插件目录 `plugin.svg`（首选）/`plugin.png`…；SVG 多色用 `ui.Image` 保色。
- 软件图标：`resources/icon.svg`（圆角满幅 tile + 线性渐变 `#5b8def→#8a63e8` + 白色扳手/螺丝刀路径），用 `go run ./tools/mkicon` 由 `tools/mkicon`（qlmanage→sips→`tools/transparency` 置圆角外透明）生成 `resources/icon.png`。**圆角外要透明（不是裁剪）**，否则 Dock 有白边。
- chat 插件图标：`plugins/chatBox/plugin.svg`（渐变 tile + 白聊天气泡），`go:embed`。
- 各 rail 按钮用用户给的 SVG：设置（齿轮）、日志（文档+放大镜）、插件（网格/既定）、添加应用（＋）。

---

## 9.5 日志（调用后显示在「日志」对话框，按来源分组 + 级别着色）

应用内有一个日志环形缓冲（`logs.go`，最近 4000 行），左侧栏底部的「日志」按钮
打开它：`ui.Segmented` 切换来源（平台 / 各插件），每行按级别着色。

### 发日志的 API（package main，直接调用）
```go
LogInfo(group, format, args...)     // 一般信息（默认灰白）
LogSuccess(group, format, args...)  // 成功（绿）
LogWarn(group, format, args...)     // 警告（橙）
LogError(group, format, args...)    // 错误（红）
Logf(group, level, format, args...) // 通用，level = "info"/"success"/"warn"/"error"（"" 同 info）
```
- `group` = 来源名，决定它归到哪个分段：**"平台"** 表示应用自身，插件用自己的 id
  （如 `"chatBox"`、`"launcher"`）。它对应日志对话框顶部的一个切换项。
- `format/args` 同 `fmt.Printf`（`LogInfo("平台","端口 %d 被占用", 8080)`）。
- 例：
  ```go
  LogInfo("平台", "服务已启动")
  LogSuccess("chatBox", "连接成功")
  LogWarn("launcher", "端口 8080 被占用")
  LogError("launcher", "读取失败: %v", err)
  ```

### 普通 Go `log`
平台已 `installLogSink()` 把标准 `log` 重定向进同一缓冲（带时间戳），也归到对话框里：
`log.Printf` 的行按前缀自动分组——`plugin <id>: …` 归到「插件 <id>」，`toolbox:/platform:/launcher:` 等归到「平台」，其余默认「平台」。
（JS 插件的 `console.log` / 平台 `Host.Log` 会以 `plugin <id>: …` 形式进来。）

### 级别与颜色
- 级别只影响对话框里的**颜色**（success 绿 / warn 橙 / error 红 / info 默认灰白），不影响分组。
- 「日志」对话框：「平台」分段置顶，其余插件按名排序；顶部 `清空` / `关闭`。

> 提示：`Log*` 函数写成线程安全（内部加锁），可在任意 goroutine 调用。

---

## 10. 验证方式（无窗口也可）

- 每次改完：`GOROOT=/opt/homebrew/Cellar/go/1.27.3/libexec go build ./...` 必须过；`go vet ./...`；相关包 `go test`。
- **离屏渲染自检**：`tt := ui.NewTester(a.platform.view, W, H); tt.SetTitleBar(ui.TitleBar{Height:28,Left:61}); tt.Frame(); png.Encode(f, tt.Image())`；`tt.Texts()` 断言文本、`tt.Find(label)` 定位、`tt.Click/Key` 交互、`tt.Menu()/ChooseMenuItem()` 测菜单。
- 平台测试：`platform_test.go`（rail 列插件、按插件切 tab、禁用/移除、插件设置、日志分组、app 变成 rail 插件等）。
- launcher 测试：`plugins/launcher/*_test.go`（store 往返、每个 app 一个插件、失败不重试、窗口矩形解析、helper 可编译并 list）。
- 运行打包产物前先退出旧实例（关窗口只是隐藏）。
- `go test ./...` 可能被用户侧 WIP 的 composeManage 交互测试拖慢，必要时按包跑。

---

## 11. 现状与后续可做

已完成：平台壳 + 插件系统（Go/JS）+ chatBox 抽成独立插件 + 应用启动器（Web/CLI 内嵌）+ 图标体系（`plugin.*` 约定、可换 SVG）+ 日志（按来源分组 + 分段切换）+ 改名 toolBox + 固定自签名打包 + `make watch` 改完自动打包。

可继续：

- （可选，已移除）若要恢复 GUI 窗口嵌入：按 `macos-native-window-capture-implementation.md` 做 ScreenCaptureKit 流 + IOSurface + Metal。
- GUI 应用激活时可选把平台顶部 tab 带也隐藏、让应用占满整窗。
- 插件市场（发布/更新/权限复审）打磨。
