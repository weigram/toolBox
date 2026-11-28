# 终端插件 · 开发记录（agent.md）

> 把「做一个多标签的本地终端，参考 Motty」这件事做出来之后的交接文档：目标、
> 架构决策、设置对照表、踩过的坑、验证方式。新人/新会话读它即可接着干。

---

## 1. 目标

在 **toolBox**（Go + mygo 原生 UI 的插件平台）里做一个内置插件 `terminal`：

- **多标签**：标签画在窗口顶部的标签带里（平台把 `TabbedPlugin.TabBar` 交给
  当前插件自己画），可以新建、关闭、拖动排序、双击改名、按 ⌘1..9 切换。
- **只做本地终端**：每个标签是一个真实 PTY 里的登录 shell。**不**做 SSH / SFTP /
  AI / 命令补全 / 片段 / 录制 / 广播输入这些 Motty 的其它功能。
- **支持 Motty 针对本地终端的全部设置**（见第 5 节）：字体字号、行高、光标、
  配色方案、内边距、透明度、行号栏、滚动条、回滚行数、选中即复制、右键粘贴、
  链接单击、响铃、桌面通知、剪贴板（OSC 52）策略、分词字符、Shell 路径、启动
  目录、启动命令、标签标题来源/序号/改名/关闭确认。
- 设置**存在插件自己的 `state.json`**，界面在插件内（标签带右侧的齿轮），
  不占用平台「插件设置」那张通用表单。

---

## 2. 关键架构决策（以及为什么）

| 决策 | 结论 | 原因 |
|---|---|---|
| 插件形态 | **内置 Go 插件，自绘原生 UI** | 卡片流（JS Page 模型）做不出「标签 + 终端画布」。 |
| 终端引擎 | 用仓库里的 `toolbox/vt`（Motty 的 `internal/term`） | 备用屏、宽字符、链接、kitty 键盘协议、图片协议都在里面；`composeManage` 也在用。为此把 `plugins/composeManage/vt` 移到了仓库根 `vt/`，两边共用。 |
| PTY | `github.com/Kodecable/crosspty` | Unix 与 Windows（ConPTY）都真 tty；`close()` 先礼后兵。 |
| 标签画在哪 | `plugin.TabbedPlugin.TabBar`（窗口最上面一条） | 和 chatBox 的聊天标签同一个位置，符合「浏览器式标签」的预期；插件内容区就只剩终端本身。 |
| 键盘输入 | 画布自己 `Focusable()+Focus()+TextCaret(rect)+HandleInput` | 不再像 `composeManage` 那样藏一个透明 `TextInput`：IME 候选窗直接落在 shell 光标处，中文输入不用额外处理。 |
| 剪贴板 | 输入处理里**只记意愿**，下一帧 build 时调 `Context.WriteClipboard/ReadClipboard` | mygo 的 `Context.Read/WriteClipboard` 只在「正在 build 视图」时有答复；在输入回调里调用会静默无效（`mygo.Clipboard` 在无 app 的 Tester 里会死等主循环）。 |
| PTY 线程 → UI 线程 | 只经 `chan`（cwd / 剪贴板询问）+ `atomic`（响铃闪烁、上次响铃） | `vt.Write` 的回调是在**持有 session 锁**时同步执行的，回调里再拿锁就死锁；设置与标签名用快照（`atomic.Value` / `session.name`）给回调读。 |
| 目录跟踪 | OSC 7（有则用）+ 3 秒一次的进程 cwd 轮询（macOS `lsof`、Linux `/proc`） | 不往用户的 shell 里注入 rc 脚本；没有 shell 集成也能让标签名和「在此目录新建」跟上 `cd`。 |
| 配色方案 | 内置 11 个 + 读 `<dataDir>/schemes/*`（Xresources 写法） | Motty 的方案就是 Xresources 片段，同一个解析器既读内置也读用户的。 |
| 结束 shell | 关闭标签时若 shell 还活着，默认先问一句 | 对齐 Motty 的 `terminal_close_confirm`；可在设置里关掉。 |

---

## 3. 文件结构

```
plugins/terminal/
├── plugin.go     # Options、New、SetWin、Info/Dir/View/Dispose、方案与标签名、节流重绘
├── model.go      # tab、state.json（settings + tabs + active + lastDir）、增删改查
├── settings.go   # 设置结构体、Motty 默认值、normalize/clamp、shell 参数、字号缩放
├── session.go    # 一个标签的 PTY + vt.Terminal：读写、resize、选择、搜索、链接、
│                 # 响铃/通知/剪贴板/cwd 回调（全部线程安全）
├── input.go      # 键盘/鼠标/滚轮/IME 文本 → PTY；Ctrl/Alt 字符、光标键、鼠标上报
├── paint.go      # 画格子：配色、选区、查找高亮、行号栏、光标、滚动条、提示条
├── scheme.go     # 方案解析（Xresources）与内置方案
├── find.go       # 查找栏（⌘F）与匹配高亮/跳转
├── settingsui.go # 五页设置界面：外观 / 行为 / 启动 / 标签 / 快捷键
├── tabs.go       # 标签带、标签菜单、拖动排序、改名
├── ui.go         # 内容区：画布 + 查找栏 + 各类确认框（改名/关闭/粘贴/剪贴板）
├── icons.go      # 标签带的图标（SVG，currentColor）
├── terminal_test.go
└── agent.md
```

平台侧接线：

- `app.go`：`newTerminal()`；`start()` 里窗口建好后 `terminalPlugin().SetWin(a.win)`。
- `platform.go`：`p.reg.Register(a.newTerminal())`；JS 加载器跳过 `terminal` 目录；
  `pluginIcon()` 里 `case "terminal": return terminalIcon`，并在 `pluginIconSource()`
  里把它标成 own（图标是带自己颜色的整块图，按图片绘制而不是按主题单色描边）。
- `plugins_embed.go` 不涉及（内置 Go 包）。

---

## 4. 功能清单

### 标签带（窗口顶部）
- 每个标签：终端图标 / 序号（可开）、名字、关闭按钮（选中或悬停时显示；可设常显）。
  标签宽度只由名字决定（120–196 DIP，超出用 … 截断）：**激活不加粗**、关闭按钮始终占位，
  所以切换标签时整条标签带不重新排版。
- `＋`：新建终端（在**当前标签的目录**里开）。
- 右侧：终端外观（跟随系统 / 浅色 / 深色，点一下循环，右键直接选；**只改终端自己的配色**，不动整个应用）、查找、设置。
- 双击标签改名（可关）；右键菜单：新建 / 在此目录新建 / 复制标签 / 重命名 /
  重开 Shell / 清屏 / 在访达中打开目录 / 关闭 / 关闭其他。
- 拖动排序（松手落到指针下那一格）。

### 终端画布
- 真 PTY + `vt` 模拟器；备用屏（vim/top）、宽字符、组合字符、超链接、鼠标上报、
  kitty 键盘协议、焦点/括号粘贴、OSC 7/9/52/99、DECSCUSR 光标形状都在。
- 选中：单击拖动、双击选词、三击整行；`⌘C`/`Ctrl+⇧C` 复制；`选中即复制`可开；
  没有选区时 `Ctrl+C` 仍是中断。
- 右键：菜单（复制/粘贴/全选/查找/清屏/重开/新建/关闭/设置），或「右键粘贴」开时直接粘贴。
- 多行粘贴默认先确认（可关）。
- 链接：默认 `⌘点击`，开了「链接单击打开」就直接点。
- 滚轮：程序要鼠标就上报；备用屏没要鼠标就发光标键（alternate scroll）；否则滚历史。
- `Shift+PageUp/PageDown` 翻页；macOS `Option+←/→/Delete` 发 `ESC b/f/DEL`。
- 查找（⌘F）：键入即搜，`Enter` 下一个、`⇧Enter` 上一个，匹配行用琥珀色高亮。
- 光标：方块/竖线/下划线、闪/不闪、粗细；程序用 DECSCUSR 指定时以程序为准。
- 行号栏：关 / 时间 / 行号 / 两者，只给写过的行显示；分隔符字符可改。
- 滚动条、内边距、透明度（只作用于终端底色）、字体族/字号/行高/字重、加粗提亮。
- shell 退出后画面上留「进程已退出 — 按 Enter 重开」；按 Enter 原地重开。
- 重启应用后标签与各自目录都恢复（`state.json`），shell 在标签第一次显示时才启动，
  不在后台白白占着进程。

### 设置（标签带齿轮 → 五页）
外观 / 行为 / 启动 / 标签 / 快捷键；「恢复默认」一键回到 Motty 的本地终端默认值。
「外观」页里也有「终端外观（跟随系统 / 浅色 / 深色）」，与标签带上的按钮同一份设置；
它只切换终端自己的深/浅配色方案，不改变应用平台的主题。
设置窗口高度固定（按窗口大小取 360–620 DIP），只有中间内容滚动，底部「恢复默认 / 完成」
沉底，切换页签时窗口不跳。

---

## 5. Motty 设置对照表（只列本地终端相关的）

| Motty 设置 | 本插件字段 | 说明 |
|---|---|---|
| `terminal_font_family` / `_size` / `_line_height` | `FontFamily` / `FontSize` / `LineHeight` | 留空 = 系统等宽（macOS Menlo）；行高以**字体自身行框**为 1×，compact 0.9 / roomy 1.2 |
| `terminal_font_main_weight` / `_bold_weight` | `FontMainWeight` / `FontBoldWeight` | 100–900 |
| `terminal_font_fallbacks` | `FontFallbacks`（从已安装字体里选）+ `builtinFallbacks` | 主字体缺的字形（Nerd Font 图标、符号）由回退字体补；见第 6 节 |
| `terminal_cursor` / `_cursor_steady` / `_cursor_thickness` | `CursorShape` / `CursorBlink` / `CursorThickness` | 程序 DECSCUSR 优先 |
| `terminal_scheme_dark` / `_scheme_light` | `SchemeDark` / `SchemeLight` | 跟随应用深浅色；`<dataDir>/schemes` 可加自定义 |
| `terminal_padding` | `Padding` | 0–24 |
| `terminal_transparency` | `Transparency` | 只作用于终端底色（不改窗口材质） |
| `terminal_gutter` | `Gutter` / `GutterChar` | off/time/numbers/both |
| `terminal_scrollback` | `Scrollback` | 0–200000 行 |
| `terminal_scrollbar` | `Scrollbar` | |
| `terminal_copy_on_select` | `CopyOnSelect` | |
| `terminal_right_click_paste` | `RightClickPaste` | |
| `terminal_link_plain_click` | `LinkPlainClick` | |
| `terminal_word_separators` | `WordSeparators` | 双击选词 |
| `terminal_bell_off` / bell 行为 | `Bell` | off/system/visual |
| `terminal_notifications` | `Notifications` | OSC 9 / 99 |
| `terminal_clipboard` | `ClipboardAccess` | allow/ask/block（OSC 52） |
| `terminal_paste_confirm` | `PasteConfirm` | 多行粘贴先问 |
| `terminal_intense` | `IntenseBold` | 粗体用亮色 |
| `terminal_input_click` | ✗ 未做 | 需要 shell 集成发 OSC 133 提示符标记；本插件不注入用户的 rc，所以不给这个开关 |
| `local_start` / `last_local_directory` | `StartDir` / `StartDirPath` / `LastDir` | remember/home/custom |
| `SettingsLocalShell` | `ShellPath` | 留空 = `$SHELL`（Windows PowerShell） |
| `SettingsLocalStartupCommands` | `StartupCommands` | 每行一条，新 shell 启动后输入 |
| 界面外观（Motty 工具栏的太阳/月亮按钮） | `Theme` | 跟随系统 / 浅色 / 深色，**只影响终端**（`c.Theme().Dark` 只用来判断「跟随系统」时该用哪一套方案）；启动时恢复 |
| `terminal_tab_title` | `TabTitle` | auto（程序标题→目录）/ directory / title |
| TabNumbers / `tab_double_click` / 关闭确认 | `TabNumbers` / `TabRename` / `TabConfirm` / `TabCloseButton` | |
| 快捷键（new_tab / close_tab / next/prev_tab / tab_number / zoom / find / clear） | `tabs.go` + `ui.go:registerShortcuts` | 见设置页「快捷键」 |

**不做的**（明确排除）：SSH/SFTP/远程工具、AI 助手、命令补全/片段/命令历史、会话录制与
导出、分屏/广播输入、代理、标签分组、主题以外的界面设置。

**做不到的**：`terminal_input_click`（点输入行移动 shell 光标）需要 shell 在启动
时注入 OSC 133 提示符标记，本插件不往用户的 rc 里写东西，所以不给这个开关；
窗口级毛玻璃透明（`terminal_transparency` 只让终端底色半透明）。

---

## 6. 踩坑记录（重要）

- **`vt.Write` 的回调在 session 锁里**：响铃/通知/剪贴板/cwd 的回调里**不能**再拿
  `session.mu`，也不能读 UI 的标签/设置（会被 UI 线程并发改）。做法：cwd 与剪贴板询问
  走 channel；响铃用 atomic 节流；通知标题读 `session.name`（UI 每帧写进去的
  `atomic.Value`）；设置读 `settingsSnap`。
- **`Context.WriteClipboard/ReadClipboard` 只在 build 时有答复**：在输入回调里调用会
  静默失败；`mygo.Clipboard` 在 Tester（没有 app）里会**死等主循环**。所以复制/粘贴都
  先记在 `copyPending` / `pastePending`，下一帧 `flushClipboard` 里做。
- **画布抢焦点**：不要每帧 `Focus()`。只在点击、切换标签、关掉查找/设置时置
  `focusReq`，否则设置框里的输入框会被不停抢走焦点。
- **宽字符与光标定位**：一格里画一段连续文本（同一段样式一次 `RichText`），每段用
  `列 × cellW` 绝对定位，这样中文/emoji 不会把后面的列挤歪。
- **Tester 里点不到终端**：`Tester` 的指针坐标是**窗口坐标**，画布在标签带下面
  （30 DIP）；拖选测试要用 `30 + padY + row*lineH`，否则选到空白行、复制为空。
- **单元格度量**：`cellW` 用 `MeasureText("M")` 得到；画布尺寸每帧按实际盒子
  resize 网格（PTY 也随之 resize），不要用固定 100×24。
- **主题按钮只动终端**：按钮/设置改的是 `settings.Theme`，`View` 每帧用
  `terminalDark(c.Theme().Dark)` 算出终端该用深色还是浅色方案，再交给模拟器的默认色。
  以前那版会调 `mygo.Theme.SetSource` 改整个应用，已经去掉（应用外观由应用自己决定）。
- **Nerd Font 图标显示成「?」**：提示符的 powerline 箭头、`eza --icons`/`ls --icons`
  的文件夹与文件图标，都是 **Nerd Font 的私用区码位**，普通等宽字体（Fira Code、
  SF Mono、Menlo）里没有这些字形。Ghostty 与 Motty 之所以能显示，是因为它们**内置**
  了 `Symbols Nerd Font`（在各自的可执行文件里）；本插件按 Motty 的思路做**回退链**：
  主字体 → 设置里挑的回退（`FontFallbacks`，从「选择…」的本机字体列表里勾）→
  **本机已安装、名字里带 `Nerd Font` / ` NF` 的家族**（自动识别）→
  `builtinFallbacks`（常见 Nerd Font 家族名、Apple Symbols、Menlo）→ monospace。
  mygo 的文字引擎把逗号后的每个字族都变成 Core Text 的 cascade list，缺的字形按
  顺序往后找。所以机器上装了任意 Nerd Font（例如
  `brew install --cask font-meslo-lg-nerd-font`），**不配置也立刻显示图标**；
  也可以把某个字族显式加到「字体回退」里，或者直接把它选成主字体。
  回退名单只从本机已安装字体里勾选，没有手填、也没有额外的字体目录。
- **行高必须来自字体，不能假设**：早先按 `字号 × 1.35` 算格子高度，遇到
  `Meslo LGL` 这类行框特别高的 Nerd Font（13pt 行框 20.2 DIP）时，背景色块只有
  17.5 高、字形却有 20.2 高，powerline 箭头和色块就对不齐、像被切开。现在
  `cellMetrics` 先量出字体的行框 `textH`，`lineH = textH × 行高系数`，文字按
  `(lineH-textH)/2` 居中，色块和字形同高；方块光标也改成**直角满格**（圆角会像
  一颗浮着的小药丸）。
- **Core Text 的 cascade 只跟在「具体字族」后面**：主字体如果是 generic
  `monospace`，装了 Nerd Font 也不会补图标（实测 PUA 码位仍是豆腐块）；主字体是
  `Menlo` 这类具名字族时，`Menlo, MesloLGL Nerd Font Mono` 渲染出的图标和直接
  用 MesloLGL 一模一样。所以「字体」为空时主字体取平台的具体等宽字体
  （macOS Menlo / Windows Consolas / 其他 DejaVu Sans Mono），Nerd Font 靠回退
  链补图标，不用手选。
- **颜色 0 号**：直接用方案的 `color0` 当背景（透明色透明）、前景不“提亮黑”，这样
  Windows Terminal / Dracula 这些方案才是它们本来的样子。
- **`go test` 里启动真 shell**：`Options.Headless: true` 用一个只写不读的模拟器，
  输入会回显，测试和截图都稳定；真 shell 的联调用 `TestTerminalRealShell`。

---

## 7. 构建 / 验证约定

- 每次改完都要 `go build ./...`、`go test ./...`、`gofmt -l`（本仓库的标准）；
  本机 `GOROOT` 若是 `/usr/local/go`，构建用
  `GOROOT=/opt/homebrew/Cellar/go/1.27.3/libexec go ...`，`go test` 加 `-vet=off`。
- 截图自检（不需要窗口）：
  ```sh
  TERMINAL_SNAPSHOT=/tmp/termshots GOROOT=... go test ./plugins/terminal -run TestTerminalSnapshot
  # 得到 dark.png / light-gutter.png / settings.png / find.png
  ```
- 真实 PTY 联调：`TestTerminalRealShell`（不带 `-short` 就会跑，起一个登录 shell、
  输入 `echo toolbox-ok` 并等回显）。
- 真窗口里看效果：`make build` 或 `make watch` 后启动 `build/.../toolBox.app`。

---

## 8. 测试

`plugins/terminal/terminal_test.go`：

- `TestTerminalSettings`：默认值、空值补默认、越界收紧、JSON 往返。
- `TestTerminalStore`：新库一个标签、保存/重读、损坏文件回退并留 `.corrupt`。
- `TestTerminalTabs`：新建落位、邻居环绕、拖动排序、删除、最后一个不能删。
- `TestSchemeLibrary`：内置方案、自定义方案文件、缺色回退、深浅列表、坏文件拒绝。
- `TestTerminalRender`：画布 + 标签带渲染、第二个标签、点击画布拿到输入焦点。
- `TestTerminalTypeAndFind`：键入回显 + 查找命中。
- `TestTerminalScrollbackAndSelection`：回滚、全选取字、清屏回底。
- `TestTerminalShortcuts`：⌘T/⌘1/⌘W/⌘= /⌘0。
- `TestTerminalSelectionCopy`：拖选 + ⌘C 进剪贴板。
- `TestTerminalPasteConfirm`：多行粘贴先问、确认后落到终端。
- `TestTerminalRightClickPaste`：右键直接粘贴且不弹菜单。
- `TestTerminalCloseConfirm`：shell 还活着时关闭先问。
- `TestTerminalRename` / `TestTerminalTabTitleSources`：标签名规则。
- `TestTerminalKeyEncoding`：Ctrl 字母、Alt 字母、特殊键的字节。
- `TestTerminalRealShell`：真 PTY 联调。
- `TestTerminalFontList` / `TestTerminalFontPicker` / `TestTerminalFallbackPicker`：
  字族回退链的顺序与去重、主字体选择器、回退字体勾选（加/取消）。
- `TestTerminalSnapshot`：出图（见上）。

平台侧：`platform_test.go` 的 `TestTerminalPluginShowsItsOwnTabs`（标签带属于终端
插件、不泄漏聊天标签、rail 有条目）。