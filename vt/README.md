# vt：内置的 VT/xterm 终端模拟器

从 2026-11 起，终端解析用的是现成的模拟器：自己写的那套只支持 SGR + 光标的
子集，遇到备用屏（vim/top）、行内链接、宽字符、DECCKM 就会错位。

- 出处：https://github.com/t8y2/motty 的 `internal/term`（MIT）。
- 只做了机械改名：`package term` → `package vt`；逻辑一行未改。
- 测试文件没有一起抄过来（约 264 KB），需要回归时去上游跑。
- 上游只依赖 `github.com/vivaui/viva/gfx` 里的按键类型。仓库里用
  `third_party/viva` 提供同名模块的最小实现（`gfx` 包，仅类型常量），
  再通过 `go.mod` 的 `replace` 接上，所以这份源码保持原样、方便以后整体
  升级。

用法与分工：

| 使用方 | 文件 | 作用 |
| --- | --- | --- |
| `plugins/composeManage` | `pty.go` | 「命令」页的 PTY：crosspty 起 shell，字节喂给 `vt.Terminal`，回写 `SetReply` 应答查询 |
| `plugins/composeManage` | `vtcolor.go` | `vt.Cell` → `ui.Span`（那个页面的配色） |
| `plugins/terminal` | `session.go` | 真正的终端插件：多标签 PTY、滚动、选择、链接、通知、剪贴板、搜索，全部用本包的公开 API |
| `plugins/terminal` | `paint.go` | 按配色方案画格子、光标、选区、行号栏与滚动条 |

`plugins/terminal` 用到的公开 API（都在这里实现）：`SetReply`、`SetBell`、
`SetNotify`、`SetClipboardWrite`、`SetCwdChange`、`SetClock`、`SetScrollbackLimit`、
`SetDefaultCursor`、`SetDefaultColors`、`SetWordSeparators`、`Search`/`SearchFrom`、
`LinksAt`、`InputMove`、`RevealLine`、`Row`/`ViewLine`/`LineNumber`、`AppendMouse`、
`EncodeKeyEvent`/`EncodePaste`。
