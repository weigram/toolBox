# toolBox

English | [简体中文](README.zh-CN.md)

[![build](https://github.com/weigram/toolBox/actions/workflows/build.yml/badge.svg)](https://github.com/weigram/toolBox/actions/workflows/build.yml)

A small plugin platform for the tools you reach for every day — your web chats,
a terminal, Docker Compose projects, your hosts file, your own local pages — in
one native window. Each tool is a **plugin**: it gets an entry in the rail on
the left, and it owns its tabs and its page.

Built with [mygo](https://github.com/egoist/mygo): pure Go, no cgo, no frontend
build. The window is native UI drawn by mygo, pages run in the system's own web
view (WKWebView on macOS), and one binary is a dozen or two megabytes.

```
┌────┬──────────────────────────────────────────────────────┐
│    │ ChatGPT × │ Claude × │ ＋          ← the plugin's tabs │
│ ▣  ├──────────────────────────────────────────────────────┤
│ ▣  │                                                      │
│ ▣  │        what the plugin draws: a chat page, a         │
│ ▣  │        terminal, a list of compose projects, …       │
│ ▣  │                                                      │
│    │                                                      │
│ 🧩 │                                                      │
│ 📋 │                                                      │
│ ⚙  │                                                      │
└────┴──────────────────────────────────────────────────────┘
 rail: one entry per plugin, then plugins · logs · settings
```

## Download

Prebuilt files are on the [releases page](https://github.com/weigram/toolBox/releases):

| Platform | Files |
| --- | --- |
| macOS, universal (Intel and Apple silicon) | `toolBox.zip` (the `.app`), `toolbox-<version>.dmg` |
| Windows, x64 | `toolbox-setup-<version>-amd64.exe` (installer), `toolBox.exe` (portable) |
| Linux, x64 and arm64 | `toolbox-<version>-linux-<arch>.tar.gz` (with `install.sh`), `toolbox_<version>_<arch>.deb` |

None of them is signed with a paid certificate. On macOS, right-click the app
and choose Open the first time, or run `xattr -dr com.apple.quarantine toolBox.app`;
on Windows, SmartScreen hides it behind 更多信息 → 仍要运行. Linux needs
WebKitGTK 4.1 and GTK 3 (`libwebkit2gtk-4.1-0` on Debian and Ubuntu,
`webkit2gtk4.1` on Fedora).

## What is inside

| Plugin | What it does | Needs |
| --- | --- | --- |
| **chatBox** | Your web chats in one place: every chat is a tab, the dock on the left lists the chats you pinned or opened, and each one can carry its own proxy, CSS and JS. The original app, now a plugin. | — |
| **Terminal** | Local terminal with tabs, colour schemes, fonts and scrollback. Modelled on Motty's settings; nothing connects to a remote host. | a shell on the machine |
| **Compose 管理** | A workspace of Docker Compose projects: a tree in the sidebar, Logs / Editor / Services tabs, start and stop, log streaming, port-conflict detection. | Docker with the compose plugin |
| **Switch Hosts** | hosts file manager: many local and remote hosts sources, folders and combinations, written into the system hosts in one click. A pure-Go port of SwitchHosts. | administrator rights to write hosts |
| **Launcher** (under 应用) | Your own local web apps (`http://localhost:3000`, a local `.html` file) and command apps (`go run .`, a script) run inside toolBox, each with its own rail entry. | — |

![The plugin manager: enable, remove, or install a plugin](docs/plugins.png)

![The terminal plugin](docs/terminal.png)

## The platform

- **The rail** is the whole app menu: one icon per plugin, then the plugins
  manager (🧩), the logs (📋) and the settings (⚙). **Drag an icon up or down to
  reorder the rail**; a plugin turned off keeps its folder and its data but
  loses its entry.
- **Each plugin owns its top row.** chatBox draws its open chats there, the
  terminal its shells, a page-less plugin an empty band of the same height —
  never another plugin's tabs.
- **Plugins manager** (🧩 in the rail): turn a plugin on or off, remove it, open
  its own settings (the gear on its row), and install new ones — from a GitHub
  repository (`owner/repo`), from a folder on this computer, or from a zip.
- **Two kinds of plugin**: a **builtin** one is Go code that draws native UI
  with mygo and may embed web views (chatBox, terminal, compose, Switch Hosts);
  a **JS** one is a folder with `plugin.json` + `index.js`, run on goja, that
  returns the platform's `Page` model (sections, cards, lists, links) and the
  platform draws it — so every JS plugin looks like it belongs. A JS plugin gets
  `host.setting`, `host.storage`, `host.log` and `host.t`, and its settings form
  is generated from `settings` in `plugin.json`. See
  [docs/PLUGIN_GUIDE.md](docs/PLUGIN_GUIDE.md).
- **Logs** (📋) shows what the app and the plugins logged, filtered by plugin,
  which is where a plugin that fails to load says why.
- **Global shortcut** (settings): shows or hides the window from any
  application. It is recorded by pressing the keys, checked against the system
  before it is turned on, and off by default. The window's own pin keeps it
  above the other applications.
- **Closing the window does not quit**: it hides, so the shortcut keeps working;
  `⌘Q` is what quits.
- **Dark and light** follow the system.

## chatBox, the plugin

The rail entry opens the chat aggregator: the dock lists the chats that are
pinned or open, the top row is the chats as tabs, and the rest is the page.

- **Built-in chats**: ChatGPT, Claude, Gemini, DeepSeek, Doubao, Kimi, Qwen,
  Zhipu Qingyan, Ernie, Tencent Yuanbao, Grok, Mistral, Perplexity, Copilot —
  ordinary chats, rename them, change their URL, delete them, restore them.
- **Your own**: name, URL and icon (PNG, JPEG, GIF, WebP, BMP, SVG, ICO), or
  recognised from the page's `<title>` and `<link rel="icon">`.
- **Pinned chats stay** at the top of the dock even with their tab closed, and
  pinned icons can be dragged up and down to reorder them; the chats below them
  are the ones open now.
- **A proxy per chat**: follow the system, connect directly, or a proxy of its
  own over http, https or socks5 — every request that chat's pages make goes
  through it, and no other chat is affected. On macOS this needs 14 or later.
- **CSS and JS per chat**, injected before the page's scripts (CSS) and after
  `DOMContentLoaded` (JS), applied to the open page without a reload.
- **A browser's context menu** in the page: back, forward, reload, copy the
  selected text, copy **a link to the selection** (a `#:~:text=` fragment),
  search the web for it, open the page in your browser, inspect the element.
- **An editable address row** (hidden by default, shown from the chat's
  settings) and tabs that can be dragged to reorder.

## Building and running

**Go 1.27.3 or newer**, per `go.mod`.

```sh
make run     # go run .
make test    # the views and the plugins, no window needed
make build   # build/<os>-<arch>/toolBox.app on macOS
```

Every platform can be built from any of them — mygo needs no cgo, and the web
views are the system's, loaded at run time. mygo has a backend for **macOS,
Windows and Linux, amd64 and arm64**; other architectures compile into a file
that only says `… is not supported yet` when it starts.

| Target | Command | Files |
| --- | --- | --- |
| macOS | `go tool mygo build -platform darwin/universal` | `.app`, `.dmg` |
| Windows | `go tool mygo build -platform windows/amd64` | `toolBox.exe`, and an installer with NSIS |
| Linux | `go tool mygo build -platform linux/amd64` | `.tar.gz` with `install.sh`, `.deb` |

The name, bundle id, version and signing identity are in `mygo.json`. `make
build` signs with `toolBox Self-Signed` if that identity exists —
`scripts/sign-selfsigned.sh` creates it once, so the app keeps its permissions
(hosts writes, keychain) across rebuilds instead of being a new app every time.
CI signs ad hoc (`-sign -`), since a runner has no such identity.

## Where the data lives

`~/Library/Application Support/toolBox` on macOS (`TOOLBOX_HOME` elsewhere, and
`CHATBOX_HOME` / `MYCHATBOX_HOME` still read; a directory from the app's older
names is moved here the first time):

```
chats.json          chatBox's chats, with their proxies and CSS/JS
icons/              chat icons
plugins/            JS plugins installed into the app
pluginsData/<id>/   each plugin's own storage
pluginsEnabled.json which plugins are on
railOrder.json      the rail's order
window-state.json   where the window was
```

Cookies and site storage stay in the system web view's directories
(`~/Library/WebKit/app.toolbox.desktop/`), with one per session for a chat that
has a proxy or an isolated session.

## Writing a plugin

A JS plugin is a folder with `plugin.json` and `index.js`:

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
// index.js — return a Page, the platform draws it.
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

Install it from the plugins manager (a folder, a zip, or a GitHub repository),
then turn it on. The full field list, the `Page` model and the `host` API are in
[docs/PLUGIN_GUIDE.md](docs/PLUGIN_GUIDE.md); the platform's design notes are in
[docs/PLATFORM.md](docs/PLATFORM.md).

## The code

```
main.go            startup: name, version, data directory, the window
app.go             app state: window, dialogs, settings, shortcut, logging
platform.go        the shell: the rail, the active plugin, plugins manager
plugin/            the plugin framework: Manifest, Plugin, Host, Page, registry,
                   the goja runtime for JS plugins
plugins/chatBox/   the chat aggregator: chats, dock, tabs, proxies, injection
plugins/terminal/  PTY sessions and the terminal UI
vt/                the VT emulator the terminal draws with
plugins/composeManage/  Docker Compose projects
plugins/switchHost/     the hosts file manager
plugins/launcher/       web and command apps run inside toolBox
plugins_embed.go   the builtin plugins, embedded
plugin_install.go  installing from a repo, a folder or a zip
launchermanager.go the 应用 tab: adding and editing apps
settings.go        the global settings, logs.go the log view
widgets.go         icons and the small controls the UI is made of
third_party/mygo   mygo, with the patch that gives a session its own proxy
tools/             mkicon (the app icon), watchbuild (rebuild on change),
                   testproxy (a logging CONNECT proxy), iconinset, transparency
scripts/           sign-selfsigned.sh and the notes around it
```

## Development

```sh
make test    # ui.NewTester drives the views; plugins have their own tests
make vet
make watch   # any .go or asset change runs make build
```

`make watch` polls file times and rebuilds a second after a change, so
`build/darwin-arm64/toolBox.app` is always current; a change that does not
compile only logs the error.

The app has a self-check that runs only when an environment variable asks for
it — it opens a chat, waits for the page, prints what it found, captures the
window and exits:

```sh
TOOLBOX_DEBUG_CAPTURE=/tmp/shot.png TOOLBOX_DEBUG_URL=https://example.com/ go run .
```

Around it: `TOOLBOX_DEBUG_DIALOG=plugins|library|editor|settings|proxy` opens a
dialog first, `TOOLBOX_DEBUG_PLUGIN=terminal` opens a plugin first,
`TOOLBOX_DEBUG_PLUGIN_SETTINGS=<id>` its settings, `TOOLBOX_DEBUG_MENU=1` logs a
page's context menu, `TOOLBOX_DEBUG_RECORD=Super+Shift+K` records a shortcut,
`TOOLBOX_DEBUG_LOG=<file>` writes the log to a file.
(`CHATBOX_DEBUG_*` and `MYCHATBOX_DEBUG_*` are still read.)

## Known limits

- Checked on macOS; the Windows and Linux builds come from CI, where nobody
  clicks them. The rail, the terminals and the macOS-only pieces (the elevation
  prompt of Switch Hosts, the per-chat proxy) are where a port would show first.
- The terminal talks to a local shell only, with no SSH, no split panes and no
  session restore.
- A JS plugin can draw pages out of the `Page` model and keep its own storage;
  it cannot open web views or draw native controls (a builtin Go plugin can).
  `host.fetch` is still to come.
- The plugin manager installs from a GitHub repository, a folder or a zip —
  there is no marketplace, no versions and no automatic updates yet.

## License

MIT for the bundled mygo, see [third_party/mygo/LICENSE](third_party/mygo/LICENSE).
The app itself has no LICENSE file yet; pick one and add it at the root.