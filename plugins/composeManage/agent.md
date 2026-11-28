# Compose 管理插件 · 开发记录（agent.md）

> 本文件把「把这个插件做出来」的整段对话提炼成一份交接文档：目标、架构决策、
> 功能清单、UI 规格、踩过的坑、约定与验证方式。新人/新会话读它即可接着干。

---

## 1. 目标

在 **toolBox**（Go + mygo 原生 UI 的插件平台）里做一个 **Compose Launcher** 插件，
参考 [yingbo/compose-launcher](https://github.com/yingbo/compose-launcher)：
一个工作区里管理多个 Docker Compose 项目 —— 侧栏项目树 + 详情区
Logs / Editor / Services 三个标签，启停、日志、编辑、服务表与端口冲突。

落地形态：**内置 Go 插件**（`kind: builtin`），包在 `plugins/composeManage/`。

---

## 2. 关键架构决策（以及为什么）

| 决策 | 结论 | 原因 |
|---|---|---|
| 插件形态 | **内置 Go 插件，自绘原生 UI** | 最初写成了「数据驱动 Page」的 JS 插件，但 Page 模型只能渲染卡片流，做不出「左栏树 + 右侧标签页 + 表格」，真实界面不可用。改成 Go 插件用 `ui` 原生控件自绘。 |
| 图标来源 | **只从插件目录的 `plugin.*` 取** | 约定：插件图标 = 插件文件夹里的 `plugin.svg`（优先）/`plugin.png`…，不在代码里硬编码。内置插件无目录时用「该目录文件的内嵌副本」，两者字节一致。 |
| 数据持久化 | `<dataDir>/state.json` | 平台给每个插件独立 `pluginsData/composeManage/`，用 JSON 存项目、日志、备注等。 |
| 真实/模拟 docker | 有 docker 就真跑，否则模拟 | `useRealDocker()` 探测 `docker --version`；失败回退到「状态流转 + 日志」，任何环境都能演示、测试也稳定。 |

---

## 3. 文件结构

```
plugins/composeManage/
├── compose.go   # 插件主体：Options、New、Info/Dir/View/Dispose、SetWin、docker 执行、start/stop/save
├── model.go     # Project/LogLine/State、store（state.json）、YAML 轻量解析、command 变体、端口解析
├── ui.go        # 全部界面：侧栏树 + 详情（Logs/Editor/Services）+ 服务展开面板 + 设置/添加
├── icons.go     # 侧栏文件夹矢量图标 folderIcon
├── helpers.go    # 文件/路径/对话框/短路径省略等小工具
└── agent.md     # 本文件
```

平台侧接线：
- `app.go`：`newComposeManage()` 构造；`start()` 里 `composeManagePlugin().SetWin(a.win)`（窗口建好后注入）。
- `platform.go`：`p.reg.Register(a.newComposeManage())`；JS 插件加载器跳过 `composeManage` 目录。
- `plugins_embed.go`：示例 JS 只内嵌 `plugins/hello`（composeManage 是 Go 包，不内嵌）。

---

## 4. 功能清单

### 侧栏
- 标题 `Compose 管理` + `＋ 添加` / `⟳ 刷新`。
- 项目按**目录分组**成树：文件夹行（矢量文件夹图标 + 备注名 + 项目数）→ 项目行（状态点 + `📦 名称` + 精简路径）。
- 项目行：名称/路径各一号；路径**只显示到目录、单行、超长前面 `…` 省略、tooltip 显示完整路径**。
- 点击项目行选中；**右键菜单**：项目 → 重命名… / 移除；文件夹 → 重命名备注… / 删除该文件夹下的项目。
- 文件夹**备注名**存于 `State.FolderNotes[dir]`，可自定义显示名。

### 详情（无顶部详情头，直接标签栏）
- `Logs / Editor / Services` 用平台默认 `ui.Tabs`。
- **Logs**：等宽日志面板（行数 + 清空），记录 docker 命令与输出。
- **Editor**：工具栏（`重载` / `保存`）、`ui/editor` 代码编辑器（**行号 + YAML 语法高亮**）。
  - **保存按钮**：无改动时普通样式；**有未保存修改时变成蓝色强调色**（`ui.PrimaryButton`），底部提示「● 已修改」。
  - 保存写回磁盘（`chmod 600`），不做 `.bak` 备份。
- **Services**：
  - 平台 `ui.Table`，列：Service / Status / Host / Port / Container / Proto / Project / **操作**。
  - **操作列按钮在行内**：`停止/启动`（按运行态二选一）/ `重建` / `强建`（强制重建）。
  - **点整行**选中该服务 → 下方展开面板，含 **配置 / 日志** 两个 Tab：
    - 配置：镜像/容器名/重启策略/端口/卷/command（含注释多方案）/environment；
    - 日志：按服务名过滤本项目日志。
  - 端口冲突检测：同一 `host:port/proto` 被多个不同服务占用 → 顶部橙色横幅 + 端口黄字。

### 添加 / 刷新
- `＋ 添加` 弹应用内小面板：`选择文件…` / `选择文件夹…` / `取消`。
  - 选文件 → 导入该 `docker-compose.yml`。
  - 选文件夹 → 扫描该文件夹（自身 + 下一层子目录）导入标准 compose 文件。
- `⟳ 刷新` = 扫描根目录（`settings.rootDirs`）新增 + **把磁盘上改过的 compose 文件重新加载**（内容变则重解析 services、重建编辑器缓存）。

### 单服务动作（映射 docker compose）
| 动作 | 命令 |
|---|---|
| 停止 | `docker compose -f <f> stop <svc>` |
| 启动 | `docker compose -f <f> up -d <svc>` |
| 重建 | `docker compose -f <f> up -d --build <svc>` |
| 强制重建 | `docker compose -f <f> up -d --force-recreate <svc>` |

---

## 5. 已删除/明确不要的功能
- **.env 关联**：曾做「关联 .env」半成品，未接到 docker，后按要求**移除**（含 `Project.EnvPath` 与对话框）。
- **备份功能**：曾有点「备份」按钮 + 保存前自动 `.bak`，后按要求**移除**（`Backup` 类型、`State.Backups`、`backup()` 全删）。
- **顶部项目详情头**：原名/路径/状态那一整行**去掉**，标签栏直接贴顶。
- **侧栏顶部操作条**（启动/重命名/移除按钮）：**去掉**，改为右键菜单。

---

## 6. 踩坑记录（重要）
- **JS Page 模型做不出复杂布局** → 必须内置 Go 插件自绘。
- **内置插件建得比窗口早**：`newPlatform(a)` 在 `a.win` 创建之前，`Options.Win` 是 nil，导致对话框不弹（点添加只 toast「未选择文件」）。→ 加 `SetWin()`，在 `start()` 里窗口建好后注入。
- **`ui.Table` 行选中会整行涂蓝且压暗文字**：显式 `TextColor(muted)` 的单元格在蓝底上看不清 → 选中行改用 `AccentText`；或不用选中只用行内按钮。
- **`ui/editor` 需要铺满并给宽高**：初帧放 `Row` 里会高度塌陷成空白 → 用 `editor.View(c, st).Grow(1).FillWidth()` 直接放列里，渲染两帧后正常。
- **`Math`/数值**：JS→Go 迁移时用 `Math.imul` 之类问题不再相关；ID 用 `sha1(path)[:8]`（`projectID`）。
- **`mygo build` 默认 `--timestamp` 需连 Apple 时间戳服务器**：离线会卡十几分钟失败。→ `make build` 改为 `-sign -`（ad-hoc，秒级，离线可用）。

---

## 7. 构建 / 验证约定（重要）
- **每次改完代码都要 build**：`go build ./...` 必须过；有测试的跑 `go test ./...`；`gofmt -l` 干净。
- **Go 工具链**：本机 `GOROOT` 环境变量可能指向 `/usr/local/go`（缺 vet 工具），构建时用
  `GOROOT=/opt/homebrew/Cellar/go/1.27.3/libexec go ...`。`go test` 若报 `no such tool "vet"` 用 `-vet=off`。
- **本地自动打包**（改了代码自动出 `build/darwin-arm64/toolBox.app`）：
  ```sh
  make watch          # 常驻：改任何 .go/.json/.svg/.png → 自动 make build
  ```
  `make build` 现在用 ad-hoc 签名（`-sign -`），离线也秒级完成。
- **可视化自检**（无窗口/拿不到截图时）：用 `ui.NewTester(func(c){ m.View(c, host) }, W, H)` + `tester.Frame()`，
  再 `png.Encode(f, tester.Image())` 离屏出图；`tester.Texts()` 可断言文本。渲染测试样例见 `compose_test.go`。
- 运行打包产物前先退出旧实例（关闭窗口只是隐藏，进程还在）。

---

## 8. 测试
`plugins/composeManage/compose_test.go`：
- `TestComposeManageData`：种子 3 项目 / 2 running、服务行、start/stop 日志与状态、`NoDocker` 模拟。
- `TestComposeManageVariant`：`command` 多方案识别与切换。
- `TestComposeManageRender`：`ui.Tester` 真实渲染，点项目行选中、点 Services 标签切换并渲染表格。

> 构造时传 `Options{NoDocker: true}` 以免触发真实 `docker --version` 探测。

---

## 9. 数据模型速览
```go
Project{ ID, Path, Name, Custom, Running, Services[], LiveSvcs[], Logs[], Text, Variant, textDirty }
State{ Projects[], Selected, Tab, ShowAll, LogQuery, SvcQuery, FolderNotes{dir:name} }
```
`store` 读写 `<dataDir>/state.json`（原子写：`.tmp` + rename）。
