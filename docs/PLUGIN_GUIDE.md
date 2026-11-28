# toolBox 插件开发者指南

本指南讲怎么写一个 **toolBox 插件**：一个放在 `plugins/` 目录里的文件夹，
用一份清单 `plugin.json` 加一个入口脚本 `index.js`，给平台加上自己的页面。

> 这是**骨架版指南**，与 [`docs/PLATFORM.md`](PLATFORM.md) 的架构设计保持一致。
> 有些能力（网络请求、本地化文件、插件市场）尚在规划中，文中会明确标注"规划中"。
> 先把"数据驱动页"这条最常用的路走通，其余都会在此基础上长出来。

---

## 1. 插件是什么

一个插件 = 一个文件夹，里面**至少**两个文件：

```
my-plugin/
├── plugin.json   # 清单：id/name/version/main/navigation/settings/permissions …
└── index.js      # 入口：导出若干函数，每个函数返回一个 Page
```

- **无需构建、无需编译**。写纯 JS 即可（goja 运行时，ES5.1+ 语义）。
- 把整个文件夹丢进 toolBox 的 `plugins/` 目录，重启应用，左侧插件栏就会多出一个入口。
- 插件不直接操作界面控件；它**返回数据**（`Page` 对象），由平台统一渲染成
  卡片流 / 列表 / 外链 —— 这样每个插件长得一致，又能"大程度自定义内容"。
- 加载失败只记日志，不影响其它插件。

> 想让插件也能嵌 WebView、自绘原生控件，那是**内置 Go 插件**（`kind: "builtin"`）的事，
> 不在本指南范围。JS 插件走的是"数据驱动页"这条路线。

---

## 2. 目录结构

最小：

```
hello/
├── plugin.json
└── index.js
```

典型一点（含可选资源）：

```
hello/
├── plugin.json
├── index.js          # 入口
├── locales/          # 多语言（规划中/可选）
│   └── zh-CN.json
└── icon.svg          # 插件自带的图标（可选）
```

> `locales/` 与自带图片资源属于**规划中**的可选能力；当前版本写死中文或英文都能跑。

---

## 3. `plugin.json` 字段

```json
{
  "id": "hello",
  "name": "Hello",
  "version": "1.0.0",
  "kind": "js",
  "description": "A demo plugin: custom pages made of cards and lists.",
  "main": "index.js",
  "minAppVersion": "0.1.0",
  "permissions": { "network": [] },
  "navigation": [
    { "builtin": "home" },
    { "title": "Discover", "page": "discover", "icon": "star" }
  ],
  "settings": [
    { "key": "greeting", "label": "Greeting", "help": "Shown on the Home page." }
  ]
}
```

| 字段 | 必填 | 说明 |
| --- | --- | --- |
| `id` | ✅ | 唯一标识，决定数据目录（`pluginsData/<id>/`），不得含 `../` 等越界片段 |
| `name` | ✅ | 显示名，出现在插件栏和设置页 |
| `version` | ✅ | 语义化版本，如 `1.2.0` |
| `kind` | ✅ | 插件类型：本指南写 `"js"`；内置插件为 `"builtin"` |
| `main` | ✅ | 入口脚本，默认 `index.js` |
| `minAppVersion` | 可选 | 兼容的最旧 chatBox 版本；低于它不加载 |
| `description` | 可选 | 一句话描述，显示在设置页 |
| `navigation` | 可选 | 侧栏入口列表，见第 6 节 |
| `settings` | 可选 | 用户可填的设置项，见第 7 节 |
| `permissions` | 可选 | 权限声明；当前只认 `network`（规划中），见下文 |

`permissions.network` 是一个域名白名单数组，用于规划中的 `host.fetch`：

```json
"permissions": { "network": ["api.example.com", "*.example.com"] }
```

未声明 = 无法访问任何网络；`*.example.com` 匹配子域。**当前骨架里 `fetch` 仍是留白接口**，
声明了也不会发出真实请求。

---

## 4. 导出函数（能力）

平台执行 `index.js`，然后读取顶层声明的 `exports` 对象，把它的每个**函数**当成一个"能力"。
写一个最小插件：

```js
var exports = {};

exports.home = function () { /* 返回 Page */ };
exports.browse = function (params) { /* 返回 Page */ };
exports.setSetting = function (params) { /* 处理设置变更 */ };

// 防御性兜底：让从全局对象读 exports 的加载器也能拿到同一个对象。
globalThis.exports = exports;
```

**通用契约：**

- 每个 export = 一个能力；平台只展示它认得、你导出了的能力（"不用就不显示"）。
- 参数**永远是一个对象** `params`；没有参数时也要能接收 `undefined`。
- 返回值是一个 `Page` 对象，**或**一个 `Promise<Page>`（异步能力）。
- 抛异常会被平台捕获、记日志；不要指望它拖垮整个应用。

### 常用能力一览

| 能力 | 签名 | 何时调用 | 返回值 |
| --- | --- | --- | --- |
| 首页 | `home()` | 插件被激活、展示 Home | `Page` |
| 子页 | `browse({ page })` | 用户点进某个 `page` | `Page` |
| 设置变更 | `setSetting({ key, value })` | 用户在设置里改了某项 | 任意（`true` 表示成功） |

> 这些名字对齐 mygo-music 的约定（`home` / `browse({page})` / `setSetting({key,value})`），
> 方便把现成插件迁过来。

---

## 5. Page 数据模型

`Page` 是一个普通对象，平台据此渲染整页。结构如下：

```js
{
  title:       "页面大标题",
  subtitle:    "小标题 / 一句话副标题",
  description: "标题下方的多行说明",
  sections: [                     // 若干板块，按数组顺序从上往下渲染
    {
      title: "板块标题",
      cards: [                    // 卡片网格
        { title: "卡片", subtitle: "说明", imageUrl: "", page: "discover" }
      ],
      list: [                     // 列表
        { title: "一行", subtitle: "说明", page: "" }
      ],
      links: [                    // 外链 / 跳转
        { title: "链接", subtitle: "说明", page: "" }
      ],
      empty: "没有内容时的空态文案"  // 该板块为空时显示
    }
  ]
}
```

**字段说明：**

| 结构 | 字段 | 含义 |
| --- | --- | --- |
| `Page` | `title` / `subtitle` / `description` | 头部标题、副标题、说明 |
| `Page` | `sections[]` | 内容板块数组 |
| `Section` | `title` | 板块标题 |
| `Section` | `cards[]` | 卡片网格条目 |
| `Section` | `list[]` | 列表条目 |
| `Section` | `links[]` | 外链 / 跳转条目 |
| `Section` | `empty` | 板块为空时展示的文字 |
| `Card` | `title` / `subtitle` / `imageUrl` / `page` | 标题 / 说明 / 图片 / 点击跳转的页 |
| `ListItem` | `title` / `subtitle` / `page` | 同上，用于列表 |
| `Link` | `title` / `subtitle` / `page` | 同上，用于链接 |

**关于 `page` 字段：**
- 填了 `page` → 点击后平台调用本插件的 `browse({ page: "<那个值>" })` 打开对应页。
- `page` 为空 → 该条目不可跳转（纯展示，或用于外部链接只显示 `subtitle`）。
- 一个 `Section` 可以**同时**有 `cards` / `list` / `links`，也都可以省略。

**一个完整的 Page 示例**（就是 `hello` 插件 Discover 页的返回值）：

```js
{
  title: "Discover",
  subtitle: "Everything the Page model can draw",
  description: "Sections can mix cards, lists and links.",
  sections: [
    {
      title: "Cards",
      cards: [
        { title: "A card", subtitle: "Click to go home.", imageUrl: "", page: "home" }
      ]
    },
    {
      title: "List",
      list: [
        { title: "First row",  subtitle: "about this list", page: "discover" },
        { title: "Second row", subtitle: "about this list", page: "" }
      ]
    },
    {
      title: "Links",
      links: [
        { title: "chatBox", subtitle: "github.com/weigram/toolBox", page: "" }
      ]
    }
  ]
}
```

> 页面模型对齐 mygo-music 的 `Browse` / `Section`（那里叫 `tracks/albums/...`，
> 这里收敛成 `cards/list/links` 三种通用形态，足够表达绝大多数内容页）。

---

## 6. `host` API

平台给每个插件的 JS 环境注入一个全局 `host`，这是插件唯一的"系统调用"入口：

| 方法 | 说明 |
| --- | --- |
| `host.setting(key)` | 读取用户在设置里填的值（字符串） |
| `host.t(text)` | 翻译一段文字，跟随当前语言（`en` / `zh-CN`）；没有翻译则原样返回 |
| `host.storage.get(key)` | 读持久化的 JSON 值（跨会话） |
| `host.storage.set(key, value)` | 写持久化的 JSON 值 |
| `host.storage.remove(key)` | 删除一个键 |
| `host.log(...)` | 打日志，便于调试 |

使用示例：

```js
var greeting = host.setting("greeting") || "Hello!";
var count = host.storage.get("visits") || 0;
host.storage.set("visits", count + 1);
host.log("opened " + count + " times");
```

> **规划中**：`host.fetch(url, opts)`（受 `permissions.network` 限制）、
> `host.language()`（取当前语言代码）等。当前骨架先提供上表这些。

---

## 7. 导航、设置与多语言

### 7.1 导航 → 左侧插件栏

`plugin.json` 里的 `navigation` 决定这个插件在**左侧插件栏**里有哪些入口：

```json
"navigation": [
  { "builtin": "home" },
  { "title": "Discover", "page": "discover", "icon": "star" }
]
```

- `{ "builtin": "home" }`：内置的"首页"入口，点击调用 `home()`。
- `{ "title": "Discover", "page": "discover", "icon": "star" }`：自定义入口，
  点击调用 `browse({ page: "discover" })`。
- `icon` 可以是内置图标名（如 `star`），也可以是插件目录里的图片文件名。

平台有两级左侧竖排：最左是**插件栏**（每个插件一个图标，常驻），
插件自己声明的 `navigation` 是插件内部页面的入口。两者由平台和插件分别负责，互不干扰。

### 7.2 设置项

在 `plugin.json` 的 `settings` 里声明，平台会把它们渲染成设置表单：

```json
"settings": [
  { "key": "greeting", "label": "Greeting", "help": "Shown on the Home page." }
]
```

| 字段 | 含义 |
| --- | --- |
| `key` | 键名，用 `host.setting(key)` 读取 |
| `label` | 表单项标签 |
| `help` | 帮助文字（可选） |

用户修改设置时，平台会调用 `setSetting({ key, value })`，你可以在这里做校验或立即刷新页面。

### 7.3 多语言（规划中 / 可选）

计划支持在插件目录放 `locales/<lang>.json`：

```json
// locales/zh-CN.json
{ "My Chat Box": "我的聊天盒" }
```

页面里统一用 `host.t("My Chat Box")` 输出文字，切换语言时相关页面会重新加载。
**当前骨架尚未读取 locales 文件**，`host.t` 只做"有翻译则翻译，没有就原样返回"的兜底。
在此之前，把文案直接写成你想要的默认语言即可。

---

## 8. 发布（规划中）

> **现状**：暂只支持**本地文件夹安装** —— 把插件文件夹放进 `plugins/` 目录后重启应用。
>
> **规划**：插件市场/远程安装，形式预计为"公开的 GitHub 仓库 + 一个仓库 topic 标记"，
> 应用按 topic 发现、下载并安装；以及随包示例 `plugins/` 首次运行自动复制到用户数据目录。
> 这些能力尚未落地，接口与流程后续在 `docs/PLATFORM.md` 与仓库说明中更新。

---

## 9. 从一个最小插件开始

应用不再内置示例插件；自己建一个目录即可（放在用户数据目录的 `plugins/` 下，
或开发时放仓库的 `plugins/`）：

```
plugins/my-plugin/
├── plugin.json
└── index.js
```

步骤：

1. **新建目录** `plugins/my-plugin/`（下面给出两个文件的完整内容）。
2. **改 `plugin.json`**：换一个 `id`（如 `my-plugin`）、`name`、`description`，
   按需调整 `navigation` 与 `settings`。`id` 不能和已有的重名。
3. **改 `index.js`**：保留 `var exports = {}` 与 `globalThis.exports = exports;` 骨架，
   把 `home()` / `browse({page})` 里返回的 `Page` 换成你自己的内容；
   需要持久化就用 `host.storage`，需要设置就加 `settings` 项并用 `host.setting` 读取。
4. **重启 chatBox**，左侧插件栏出现你的入口即可预览。

一个"最小可运行"的插件长这样：

```js
// plugins/my-plugin/index.js
var exports = {};

exports.home = function () {
  return {
    title: "我的插件",
    subtitle: "由 index.js 返回的数据",
    sections: [
      {
        title: "示例",
        cards: [
          { title: "Hello", subtitle: "这是一张卡片", imageUrl: "", page: "" }
        ]
      }
    ]
  };
};

globalThis.exports = exports;
```

对应清单：

```json
{
  "id": "my-plugin",
  "name": "My Plugin",
  "version": "1.0.0",
  "kind": "js",
  "main": "index.js",
  "minAppVersion": "0.1.0",
  "permissions": { "network": [] },
  "navigation": [{ "builtin": "home" }]
}
```

---

## 10. 小结与路线图

- **已完成**：清单加载、`home` / `browse` / `setSetting` 能力、`Page` 渲染、
  `host.setting` / `host.t` / `host.storage` / `host.log`、导航与设置表单。
- **规划中**：`host.fetch`（受 `permissions.network`）、`locales/` 多语言、
  插件市场（GitHub 仓库 + topic 发现安装）、TS 预编译链。

有疑问先看 [`docs/PLATFORM.md`](PLATFORM.md)（整体架构）。
