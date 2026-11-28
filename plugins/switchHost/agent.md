# Switch Hosts 插件 · 开发记录（agent.md）

> 把 <https://github.com/SatanKiss/SwitchHost-mygo>（oldj/SwitchHosts 5 的纯 Go / MyGo 原生 UI
> 重写版）以 **内置 Go 插件**形式复刻到 toolBox 平台：记录目标、来源对照、架构决策、
> 文件结构、数据模型、踩坑与验证方式。
>
> 注意：这与「Nintendo 备份工具 switchhost（Ralim）」**无关**——本项目是 **hosts 文件管理器**。

---

## 1. 目标与来源

SwitchHosts 是一个 hosts 文件管理器：维护多份本地/远程 hosts 内容（树形：本地/远程/
文件夹/组合），勾选后聚合写进系统 hosts 文件；支持追加模式的「受管段」、去重、
远程 URL 拉取。SwitchHost-mygo 把它用纯 Go + MyGo 原生控件重写，读写
与 Tauri 版完全相同的 v5 磁盘布局。

本项目把上述能力搬进 `plugins/switchHost/`，做成 toolBox 的 **内置 Go 插件**（`kind:"builtin"`），
用 mygo 原生 UI 自绘（同仓库 `composeManage` 的做法）。

---

## 2. 来源对照（SwitchHost-mygo → 本插件）

| 上游包/文件 | 本插件文件 | 说明 |
| --- | --- | --- |
| `internal/model/model.go` | `model.go` | Node/Config 结构、v5 camelCase 读写、`SetOnStateOfItem` 选择模式、树工具 |
| `internal/hosts/*`（aggregate/text/system/append/decode/elevate） | `hosts.go` | 聚合、去重、规范化、UTF-16/编码解码、追加模式受管段、写入系统 hosts（免密 helper / osascript / pkexec / PowerShell） |
| `internal/store/*`（paths/store/atomic） | `store.go` | v5 布局（manifest/entries/config/state）、原子写 |
| `internal/app/service.go` | `plugin.go` | `Service` 服务层：树快照、Edit/Toggle/SetContent/Add/Delete/Restore、Apply/Undo、远程刷新 |
| `internal/uiapp/*`（state/tree/view/editorpane/overlays） | `ui.go` + `overlays.go` | 工具栏/侧栏树/代码编辑器主面板 + 新建编辑表单/偏好/关于 |
| `internal/uiapp/hosts_language.go` | `hosts_language.go` | hosts 语法高亮 tokenizer |
| `main.go`（窗口/托盘/菜单） | — | 由工具平台外壳负责（插件只提供 `View`），不重复实现窗口/托盘 |

**数据兼容**：读写与 SwitchHosts 5 相同的 v5 布局。区别在于**数据根目录**——上游解析
`~/.SwitchHosts` 或配置指针；插件固定用平台给的 `<dataDir>/pluginsData/switchHost`，
把一份现成的 v5 目录放进去即可直接打开、无需迁移。

---

## 3. 关键决策与边界

- **插件形态**：内置 Go 插件 + 原生 UI（左栏树 + 右侧编辑器，用 `ui/editor` 做代码编辑器）。
- **不启窗口/托盘/菜单**：这些由 toolBox 平台壳负责；插件只实现 `View`，把工具栏按钮
  （只有右侧一个设置齿轮图标）画在插件内；关于与「打开数据目录」收进偏好设置弹窗底部。
> 顶部的「应用」「刷新全部」按钮已删除：保存条目本身就会自动应用，远程条目在条目上有单独的「刷新」。
- **系统 hosts 写入**：完全照搬上游——追加模式用 `# --- SWITCHHOSTS_CONTENT_START/END ---`
  受管段，保留 head/tail；权限不足时回退到 `osascript`(macOS)/`pkexec`(Linux)/`PowerShell RunAs`(Windows)。
  **测试与演示用 `Options.SandboxHostsPath`** 重定向到一个文件，绝不碰真实 `/etc/hosts`。
- **远程条目**：仅支持 http(s) URL 拉取（8 MiB 上限），domain-list/DoH 未移植（上游较重的
  DNS-over-HTTPS 子系统），故表单只保留 URL 来源；`domainResults` 等 Extras 字段仍原样保真。
- **国际化**：上游有 zh/zh_hant 目录；本插件界面直接写简体中文（与 composeManage 一致）。

---

## 4. 文件结构

```
plugins/switchHost/
├── model.go          # Node/Config、v5 映射、选择模式、树工具
├── hosts.go          # 聚合/去重/规范化/解码/追加段/写系统 hosts（提权）
├── store.go          # v5 布局读写、原子写
├── plugin.go         # Plugin 实现 + Service 服务层（节点增删改、Apply/Undo、远程刷新）
├── ui.go             # App 状态 + View + 工具栏/侧栏树/编辑器主面板/状态栏
├── overlays.go       # 新建/编辑条目表单、偏好设置、关于、确认框
├── hosts_language.go # hosts 语法高亮 tokenizer
├── helpers.go        # fetchURL、openStoreAt、runShellCommand 等小工具
├── plugin.svg        # 插件图标（HOSTS 文件），平台从插件目录读取
└── agent.md          # 本文件
```

平台侧接线：`app.go`（`newSwitchHost()` + `start()` 里 `SetWin`）、`platform.go`
（`reg.Register` + 跳过 JS 加载）、`widgets.go`（`switchIcon` rail 兜底图标）。

---

## 4.1 侧栏搜索（支持 IP / 域名）

- 搜索框匹配 **条目标题、IP、域名**：`Service.EntryTexts()` 把每个本地/远程条目内容
  （以及 SYS 节点的实时 `/etc/hosts`）读成小写文本表；`nodeMatches` 同时看标题与内容。
- 结果缓存在 `App.entryTexts`，查询变化或 `reload()`（任何改动后）时重建，避免每帧读盘。
- 因内容命中（标题不含查询词）的条目，行内多显示一行**命中片段**（等宽灰字），说明为何被搜到；
  文件夹/组合按"子项是否命中"决定显示，搜索时自动展开。

## 5. 数据模型速览（v5）

```
Node{ ID, Type(local|remote|folder|group), Title, On, IsSys,
      URL, LastRefresh, RefreshInterval, Include[], FolderMode, Children[], Collapsed, Extras }
Config{ write_mode(append|overwrite), choice_mode, history_limit/enabled,
        remove_duplicate_records, theme, cmd_after_hosts_apply, ... } // 与 v5 config.json 同键
```

磁盘布局（root 下）：`manifest.json`（format/schemaVersion/root 嵌套 camelCase）、
`entries/<id>.hosts`（UTF-8/LF）、`internal/config.json`、`internal/state.json`（折叠状态）、
`internal/backups/`（编码转换前的字节快照）。
> v5 还有 `trashcan.json` 与 `internal/histories/`：**本插件已不读写它们**（回收站/历史功能已移除），
> 磁盘上的旧文件保持原样、不会被删除。
索引分组：聚合时 `On=true` 的节点内容 join `"\n\n"`；去重按「域名 + IPv4/IPv6 命名空间」。

---

## 6. 踩坑记录

- **包名 `switchHost` 内 `OpenAt` 两次定义冲突**（Service 与 Store 各一个）。→ Store 侧改名
  `OpenStore`，Service 侧保留 `OpenAt`（`openStoreAt` 转发）。
- **v5 首启无 manifest** → `loadManifest` 种入 `SYS` 系统节点（ID `"0"`，IsSys），保证界面有内容。
- **模态窗口需在 View 内、且仅在有 `win` 时异步**：`mutateThen` 在 `win==nil`（无头测试）时同步执行，
  保证断言确定。
- **构建缓存被沙箱拒**：默认 `GOCACHE=~/Library/Caches` 报 `operation not permitted`。→
  `GOCACHE=$PWD/.gocache`。
- **`go build ./...` 偶发 composeManage 报语法错**：为并行缓存抖动，重跑即通过；`go vet` 该包正常。

---

## 7. 构建 / 验证

```sh
GOCACHE=$PWD/.gocache GOROOT=/opt/homebrew/Cellar/go/1.27.3/libexec go build ./...
GOCACHE=$PWD/.gocache GOROOT=/opt/homebrew/Cellar/go/1.27.3/libexec go test -vet=off ./...
gofmt -l plugins/switchHost   # 应为空
```

测试 `plugins/switchHost/switchhost_test.go`（全部用 `SandboxHostsPath`，不碰真实 hosts）：
- `TestAggregateAndDedup`：聚合只取启用节点 + 去重（`# invalid hosts (repeated)` 标记）。
- `TestAppendMode`：追加受管段的 head/tail 保留与重复应用不增生。
- `TestStoreRoundTrip`：v5 落盘/重开（manifest 封装、entry 内容、config 持久）。
- `TestServiceApplySandboxed`：添加条目→写入沙盒 hosts→关闭开关后内容被移除。
- `TestRender`：`ui.Tester` 无头渲染工具栏/侧栏树/编辑器/偏好不 panic。

界面自检：`ui.NewTester(View,1200,820)` + `tester.Frame()` + `png.Encode` 离线出图核对
（编辑器页含树标签 SYS/DIR/LOC/NET、语法高亮、行号、页脚行列、状态栏；偏好设置与新建条目
表单模态均已确认布局正常）。

---

## 8. 修改 hosts 不再输密码（macOS 免密写入）

用户的诉求：每次启用/修改条目都要输管理员密码。原版 oldj/SwitchHosts 有两条路
（见其 `src-tauri/src/hosts_apply/elevation.rs`）：

| 路径 | 是否需要签名 | 效果 |
| --- | --- | --- |
| SMAppService 常驻特权助手（macOS 13+） | **需要 Developer ID**（`is_signable_build` 钉 Team ID） | 装一次，永久静默 |
| `AuthorizationExecuteWithPrivileges` + 缓存 `AuthorizationRef` | 不需要 | 一次授权，进程内有效 |

**实测结论（本机 macOS 15.8.1）**：AEWP 已被系统废掉——`AuthorizationCreate` 成功（返回 0），
但 `AuthorizationExecuteWithPrivileges` 对 `/bin/echo` 也返回 **`-60031`**
（errAuthorizationToolExecuteFailure）。因此缓存授权路线不可用；SMAppService 路线需要
Developer ID，而本项目是 ad-hoc 签名。

**采用方案：一次性安装的 sudoers 免密规则（无需签名）**

安装（**一次**管理员授权）两个 root 文件：

```
/usr/local/bin/switchhosts-apply       root:wheel 0755   # 见 assets/switchhosts-apply.sh
/etc/sudoers.d/switchhosts-<user>      root:wheel 0440
    <user> ALL=(root) NOPASSWD: /usr/local/bin/switchhosts-apply
```

之后插件用 `sudo -n /usr/local/bin/switchhosts-apply <staged>` 静默写入。

安全边界（重要）：
- sudoers 规则**不限制参数**，所以真正的边界是 **wrapper 脚本自身**：只接受 1 个参数、
  必须是 `/tmp/switchhosts-<SUDO_UID>/` 下的 `<name>.hosts`、必须是普通文件非符号链接、
  属主必须是调用者、暂存目录必须是 0700 且属主为调用者，最后只写 `/etc/hosts` + chmod 644 + 刷 DNS。
- 安装前用 `visudo -cf` 校验规则文件，避免写坏 sudoers 把 sudo 锁死。
- 文件里带注释说明如何移除；插件「偏好设置 → 写入权限」提供启用/移除（各自一次授权）。

代码位置：
- `assets/switchhosts-apply.sh`（`//go:embed` 进二进制）
- `silent_sudo_darwin.go`：`silentHelperInstalled` / `installSilentHelper`/`uninstallSilentHelper` /
  `applyViaSilentHelper`；`silent_sudo_other.go` 为非 darwin 的桩
- `elevate_darwin.go` 的 `elevateSystemWrite` 顺序：**免密 helper → AEWP（仅 `SWH_USE_AEWP=1`）→
  返回 `errElevationUnavailable`**，由 `hosts.go` 回落到单次 osascript 授权
- `hosts.go`：先直写，`EPERM` 才提权；内容未变则**完全不写、不弹**

踩坑：
- `AuthorizationExecuteWithPrivileges` 缺 `argv[0]` 会返回 `-60031`；但补上后依旧 `-60031`，
  说明是该 API 在 macOS 15 上被禁用，而非调用约定错误。
- **`cp` 在 macOS 是 `/bin/cp` 而不是 `/usr/bin/cp`**：wrapper 最初写错路径，
  导致即使 root 也会失败，已修正。

### 免密写入踩坑补充（务必读）

- **`os.TempDir()` 在 macOS 是 `/var/folders/.../T/`，不是 `/tmp`**。wrapper 只信任
  `/tmp/switchhosts-<uid>`，最初插件用 `os.TempDir()` 拼暂存路径 ⇒ 每次静默写入都被
  wrapper 拒绝 ⇒ **静默回落成 osascript 授权，表现为"仍然每次都要输密码"**。
  修法：`silentStagingDir()` 直接返回 `fmt.Sprintf("/tmp/switchhosts-%d", os.Getuid())`。
  自测方法：`SUDO_UID=$(id -u) sh switchhosts-apply.sh <路径>`，能走到 `cp` 才算校验通过。
- GUI 应用的 `PATH` 很短，`exec.Command("sudo", ...)` 可能找不到 sudo；
  已改用绝对路径 `/usr/bin/sudo`。
- 静默写入失败**不能再无声回落**：`applyViaSilentHelper` 现在通过 `hintElevation`
  （接到平台的 Toast）把原因弹出来，例如
  `免密写入未生效，已回退为密码授权：switchhosts-apply: source must be /tmp/...`。
  看到这条提示就能立刻定位是规则、路径还是权限问题。
