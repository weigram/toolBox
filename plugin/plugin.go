// Package plugin 是 toolBox 平台（Platform）的插件框架骨架。
//
// 它定义了两件事：
//   - 插件与平台之间的契约（Plugin 接口、Manifest 元信息、Host 服务）；
//   - 页面数据模型（Page / Section / Card / ListItem / Link），JS 插件与内置
//     插件都可以返回它，由平台统一渲染，保证"大程度自定义页面"又不失视觉一致。
//
// 设计见 docs/PLATFORM.md：平台只负责"壳"，插件负责"一切里子"。
package plugin

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Manifest 是插件的静态信息：id / 名字 / 版本 / 图标 / 描述 / 权限。
// 它来自内置插件的 Go 代码，或 JS 插件目录里的 plugin.json。
type Manifest struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Version       string `json:"version"`
	Description   string `json:"description,omitempty"`
	Icon          string `json:"icon,omitempty"` // 内置 SVG 名，或插件目录里的图片文件名
	Kind          string `json:"kind"`           // "builtin" 或 "js"
	MinAppVersion string `json:"minAppVersion,omitempty"`
	// Nav 声明插件在平台右侧/内部的侧栏入口（等价于 mygo-music 的 navigation）。
	Nav         []NavItem   `json:"nav,omitempty"`
	Permissions Permissions `json:"permissions,omitempty"`
	// Settings 是插件声明的设置项：平台据此在插件的设置页里生成表单，
	// 用户填好的值经 Host.Settings / host.setting 交给插件。
	Settings []Setting `json:"settings,omitempty"`
}

// Setting 是一个设置项。key 是存取值时的名字；type 省略或为 text 时是文本框，
// 也可以是 password、boolean、select（select 用 options 给出选项）。
type Setting struct {
	Key     string          `json:"key"`
	Label   string          `json:"label"`
	Help    string          `json:"help,omitempty"`
	Link    string          `json:"link,omitempty"`
	Type    string          `json:"type,omitempty"` // text | password | boolean | select
	Options []SettingOption `json:"options,omitempty"`
}

// SettingOption 是 select 的一个选项：value 是保存的值，label 是显示的文字。
type SettingOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// NavItem 是插件声明的一个导航入口：标题、目标页与图标。
// Builtin 非空时表示点它打开平台内置的一个视图（如会话列表）。
type NavItem struct {
	Title   string `json:"title"`
	Page    string `json:"page"`
	Icon    string `json:"icon,omitempty"`
	Builtin string `json:"builtin,omitempty"`
}

// Permissions 是插件声明的权限：能访问的网络主机，与能启动的进程。
// 骨架阶段只做登记，不做强制（真正的沙箱在后续版本）。
type Permissions struct {
	Network []string `json:"network,omitempty"`
	Process []string `json:"process,omitempty"`
}

// Plugin 是所有插件（内置 Go 插件、JS 插件）实现的统一契约。
type Plugin interface {
	// Info 返回插件的静态信息。
	Info() Manifest
	// View 渲染插件的整个内容区。平台把 *Host 交给它，它从中取窗口、服务与自身状态。
	View(ctx *ui.Context, h *Host) ui.Element
	// Dispose 在插件被停用/卸载时调用，释放 WebView、定时器、连接等。
	Dispose()
}

// DirPlugin 是可选的：插件能给平台它所在的目录，平台据此加载目录里的
// plugin.svg / plugin.png / plugin.jpeg 等作为插件图标（SVG 优先）。
type DirPlugin interface {
	Dir() string
}

// ShownPlugin 是可选的：插件被切到前台时平台会调 OnShown，让它的内容拿到
// 键盘焦点（例如终端把焦点交给画布）。切走时不通知，插件自己保持状态即可。
type ShownPlugin interface {
	OnShown()
}

// TabbedPlugin 是可选的：实现了它的插件，平台会在窗口顶部画出**它自己的**
// 标签栏（例如 chatBox 把打开的聊天画成浏览器式的标签）。没有实现它的插件，
// 顶部只留一条空白的标签带，绝不显示别的插件的标签。
type TabbedPlugin interface {
	// TabBar 画出插件自己的标签栏，铺满窗口顶部一行。
	TabBar(ctx *ui.Context)
}

// Host 是平台交给插件的服务集合：窗口、数据目录、设置、存储、翻译、日志与导航。
type Host struct {
	Win        *mygo.Window        // 窗口（WebView、对话框要用）
	DataDir    string              // 该插件专属的数据目录
	Settings   map[string]string   // 用户在设置里填的值
	Storage    KV                  // 跨会话持久化（JSON 值）
	Lang       func() string       // en / zh-CN
	T          func(string) string // 翻译
	Log        func(args ...any)   // 日志
	Invalidate func()              // 请求重绘
	// Navigate 打开插件内的某页；params 交给目标页的渲染逻辑。
	Navigate func(page string, params map[string]any)
}

// KV 是跨会话的键值存储，值可以是任意可 JSON 序列化的东西。
type KV interface {
	Get(key string) (any, bool)
	Set(key string, value any) error
	Remove(key string) error
}

// fileKV 是 KV 的文件实现：整个存储放在 <dir>/storage.json，读取时进内存，
// 写入时先写临时文件再 rename，保证原子性；用互斥锁保证并发安全。
type fileKV struct {
	mu   sync.Mutex
	path string
	data map[string]any
}

// NewFileKV 打开（或新建）dir 下的 JSON 存储。目录不存在会被创建。
func NewFileKV(dir string) (KV, error) {
	if dir == "" {
		return nil, errors.New("plugin: 存储目录为空")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	kv := &fileKV{
		path: filepath.Join(dir, "storage.json"),
		data: map[string]any{},
	}
	raw, err := os.ReadFile(kv.path)
	switch {
	case err == nil:
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &kv.data); err != nil {
				return nil, err
			}
		}
	case errors.Is(err, os.ErrNotExist):
		// 首次运行：内存里已是空 map，文件在第一次 Set 时才落盘。
	default:
		return nil, err
	}
	if kv.data == nil {
		kv.data = map[string]any{}
	}
	return kv, nil
}

// Get 返回键的值，第二个返回值表示键是否存在。
func (k *fileKV) Get(key string) (any, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	v, ok := k.data[key]
	return v, ok
}

// Set 写入一个键，并在同一个步骤里原子地落盘。
func (k *fileKV) Set(key string, value any) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.data[key] = value
	return k.flushLocked()
}

// Remove 删除一个键，并原子地落盘。
func (k *fileKV) Remove(key string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, ok := k.data[key]; !ok {
		return nil
	}
	delete(k.data, key)
	return k.flushLocked()
}

// flushLocked 把内存里的数据写到磁盘：先写 .tmp，再 rename，避免写到一半的文件。
// 调用方必须持有 k.mu。
func (k *fileKV) flushLocked() error {
	data, err := json.MarshalIndent(k.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := k.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, k.path)
}

// Page 是平台渲染的页面模型，也是"大程度自定义页面"的关键。
// JS 插件与内置插件都返回它，平台统一渲染成统一的头部 + 卡片流 / 列表 / 外链。
type Page struct {
	Title       string
	Subtitle    string
	ImageURL    string // 有则头部圆形大图
	Description string
	Sections    []Section
	// Custom 是插件自绘钩子（仅内置 Go 插件用）；非 nil 时优先于 Sections。
	Custom ui.Element
}

// Section 是页面的一节：一个标题，下面若干卡片、列表项、外链，或一句空态文案。
type Section struct {
	Title string
	Cards []Card
	List  []ListItem
	Links []Link
	Empty string // 这一节没有任何条目时显示的话
}

// Card 是卡片流里的一张卡：图片或彩色圆片 + 标题 + 副标题，可点击跳转。
type Card struct {
	Title    string
	Subtitle string
	ImageURL string
	Page     string // 点击后打开的页；空则不跳转
}

// ListItem 是列表里的一行：标题 + 副标题，可点击跳转。
type ListItem struct {
	Title    string
	Subtitle string
	Page     string
}

// Link 是外链列表里的一行：图标 + 标题 + 副标题，可点击跳转。
type Link struct {
	Title    string
	Subtitle string
	ImageURL string
	Page     string
}

// Registry 是插件注册表：保存注册顺序，并按 id 快速查找。
// 读多写少，用读写锁保护；All 返回的是快照，调用方可以放心持有。
type Registry struct {
	mu    sync.RWMutex
	order []Plugin
	byID  map[string]Plugin
}

// NewRegistry 创建一个空的插件注册表。
func NewRegistry() *Registry {
	return &Registry{byID: map[string]Plugin{}}
}

// Register 把一个插件加入注册表。同一个 id 再次注册会覆盖旧条目，
// 但在 order 中的位置保持不变（后注册的不打乱顺序）。
func (r *Registry) Register(p Plugin) {
	if p == nil {
		return
	}
	id := p.Info().ID
	if id == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.byID[id]; !ok {
		r.order = append(r.order, p)
	} else {
		// 覆盖时把 order 里指向旧插件的位置换成新的。
		for i, old := range r.order {
			if old.Info().ID == id {
				r.order[i] = p
				break
			}
		}
	}
	r.byID[id] = p
}

// All 返回注册的插件，按注册顺序；返回的是快照，调用方修改切片不影响注册表。
func (r *Registry) All() []Plugin {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Plugin, len(r.order))
	copy(out, r.order)
	return out
}

// Get 按 id 查找插件，没有则返回 nil。
func (r *Registry) Get(id string) Plugin {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.byID[id]
}

// Remove takes a plugin out of the registry by id, and reports whether it
// was there. The rail and the pages stop offering it at once.
func (r *Registry) Remove(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.byID[id]; !ok {
		return false
	}
	delete(r.byID, id)
	out := r.order[:0]
	for _, p := range r.order {
		if p.Info().ID != id {
			out = append(out, p)
		}
	}
	r.order = out
	return true
}
