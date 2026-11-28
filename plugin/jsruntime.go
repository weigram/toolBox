package plugin

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"
	"github.com/egoist/mygo/ui"
)

// jsManifest 是 JS 插件 plugin.json 的结构：在 Manifest 之外多一个 main，
// 指向插件入口脚本（默认 index.js）。
type jsManifest struct {
	Manifest
	Main string `json:"main,omitempty"`
}

// JSPlugin 是一个由目录里的 plugin.json + index.js 驱动的 JS 插件。
//
// 它只负责"桥接"：把 JS 导出的函数（如 home）以 JSON 进 JSON 出，
// 解析成平台 Page 模型，再交给 RenderPage。真正的页面由 JS 决定。
//
// 注意：骨架阶段每个插件一个常驻 goja 运行时，内存不做上限控制；
// 正式版需要给每个运行时设内存与 CPU 预算（goja 支持 Interrupt）。
type JSPlugin struct {
	manifest Manifest
	dir      string // 插件目录（含 plugin.json、index.js）
	data     string // 插件私有数据目录（存储落在这里）
	main     string // 入口脚本文件名
	kv       KV

	exports map[string]bool // 探测到的导出函数名集合

	mu     sync.Mutex
	rt     *goja.Runtime // 懒启动的常驻运行时
	jsMain goja.Callable // 编译后的入口（执行后其 exports 可被调用时重新取用）
	// curHost 是最近一次渲染的 Host；host 全局的 lang 读它，
	// 这样常驻运行时也能反映调用时的语言。
	curHost *Host
	// page 是插件当前打开的子页（空表示首页）。params 是点进子页时带的参数。
	// View 在有 page 且插件导出 browse 时调用 browse({page, params})，否则调用 home。
	// 平台在卡片/列表/链接被点击时通过 Navigate 更新它并触发重绘。
	page   string
	params map[string]any
}

// callTimeout 是一次 JS 调用允许的最长时间；超时的调用会被报错丢弃。
// 骨架阶段用简单的 goroutine + 超时，正式版应改用 runtime.Interrupt。
const callTimeout = 5 * time.Second

// LoadJS 加载 dir 下的 JS 插件。它会：
//   - 读 plugin.json（缺省的 kind 为 "js"，main 为 "index.js"）；
//   - 在一个一次性的 goja 运行时里执行入口，读出 `Object.keys(exports)`，
//     记下有哪些导出函数（探针运行时用完即丢，不保留）。
//
// dataDir 是插件私有数据目录，存储落在 dataDir/storage.json。
func LoadJS(dir, dataDir string) (*JSPlugin, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "plugin.json"))
	if err != nil {
		return nil, fmt.Errorf("plugin: 读 plugin.json 失败：%w", err)
	}
	var jm jsManifest
	if err := json.Unmarshal(raw, &jm); err != nil {
		return nil, fmt.Errorf("plugin: plugin.json 格式错误：%w", err)
	}
	m := jm.Manifest
	if m.ID == "" {
		return nil, errors.New("plugin: plugin.json 缺少 id")
	}
	if m.Kind == "" {
		m.Kind = "js"
	}
	main := strings.TrimSpace(jm.Main)
	if main == "" {
		main = "index.js"
	}
	if _, err := os.Stat(filepath.Join(dir, main)); err != nil {
		return nil, fmt.Errorf("plugin: 入口脚本 %s 不存在：%w", main, err)
	}
	kv, err := NewFileKV(dataDir)
	if err != nil {
		return nil, fmt.Errorf("plugin: 初始化存储失败：%w", err)
	}

	p := &JSPlugin{
		manifest: m,
		dir:      dir,
		data:     dataDir,
		main:     main,
		kv:       kv,
		exports:  map[string]bool{},
	}
	// 探针：跑一次入口，读出导出函数名。用完即丢，不保留运行时。
	names, err := p.probeExports()
	if err != nil {
		return nil, err
	}
	for _, n := range names {
		p.exports[n] = true
	}
	return p, nil
}

// probeExports 在一个一次性运行时里执行入口，并读出 exports 的键。
func (p *JSPlugin) probeExports() ([]string, error) {
	src, err := os.ReadFile(filepath.Join(p.dir, p.main))
	if err != nil {
		return nil, fmt.Errorf("plugin: 读入口脚本失败：%w", err)
	}
	rt := goja.New()
	// 探针也装一份 host，脚本顶层若碰 host.storage 等不会崩。
	p.installHost(rt, nil)
	// 用一个最小 CommonJS 外壳：exports / module.exports，让脚本按
	// `exports.home = ...` 或 `module.exports = {...}` 两种写法都能工作。
	const wrapperTemplate = `(function(exports, module, require, host){%s
;return (module.exports && Object.keys(module.exports).length) ? module.exports : (typeof exports !== "undefined" ? exports : module.exports);})`
	prog, err := goja.Compile(p.main, fmt.Sprintf(wrapperTemplate, string(src)), false)
	if err != nil {
		return nil, fmt.Errorf("plugin: 编译入口脚本失败：%w", err)
	}
	v, err := rt.RunProgram(prog)
	if err != nil {
		return nil, fmt.Errorf("plugin: 执行入口脚本失败：%w", err)
	}
	fn, ok := goja.AssertFunction(v)
	if !ok {
		return nil, errors.New("plugin: 入口脚本外壳未返回函数")
	}
	exportsObj := rt.NewObject()
	moduleObj := rt.NewObject()
	_ = moduleObj.Set("exports", exportsObj)
	requireFn := func(goja.FunctionCall) goja.Value {
		return goja.Undefined()
	}
	ret, err := fn(goja.Undefined(), exportsObj, moduleObj, rt.ToValue(requireFn), rt.ToValue(p.hostMap(rt, nil)))
	if err != nil {
		return nil, fmt.Errorf("plugin: 执行入口脚本失败：%w", err)
	}
	obj := ret.ToObject(rt)
	// Object.keys(exports)
	keysFn, ok := goja.AssertFunction(rt.Get("Object").ToObject(rt).Get("keys"))
	if !ok {
		return nil, errors.New("plugin: 无法调用 Object.keys")
	}
	kv, err := keysFn(goja.Undefined(), obj)
	if err != nil {
		return nil, err
	}
	// Object.keys 返回一个 JS 数组：要按数组元素取，不能用 Go 侧的 Keys()
	//（那会得到数组包装对象的属性名 "0"、"1"…）。
	arr := kv.ToObject(rt)
	n := int(arr.Get("length").ToInteger())
	names := make([]string, 0, n)
	for i := 0; i < n; i++ {
		names = append(names, arr.Get(fmt.Sprintf("%d", i)).String())
	}
	return names, nil
}

// SetSetting tells a JS plugin that a setting changed, when it exports
// setSetting. The value is already in the plugin's storage; this is the
// notification, so a running plugin can react without a full reload.
func (p *JSPlugin) SetSetting(key, value string) error {
	if !p.exports["setSetting"] {
		return nil
	}
	_, err := p.call("setSetting", map[string]any{"key": key, "value": value})
	return err
}

// Info 返回插件的静态信息。
func (p *JSPlugin) Info() Manifest { return p.manifest }

// Dir is the plugin's folder, where the platform looks for its icon file.
func (p *JSPlugin) Dir() string { return p.dir }

// Exports 返回探测到的导出函数名集合（副本）。
func (p *JSPlugin) Exports() map[string]bool {
	out := make(map[string]bool, len(p.exports))
	for k, v := range p.exports {
		out[k] = v
	}
	return out
}

// Dispose 释放运行时。骨架阶段没有外部资源，主要是丢引用让 GC 回收。
func (p *JSPlugin) Dispose() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.rt = nil
	p.jsMain = nil
}

// Navigate 记录插件要打开的子页并带上参数。平台在 Page 上的卡片/列表/链接被点击时
// 调用它；随后的重绘（View）会把 page/params 交给 browse。page 为空表示回到首页。
// 它只改插件自己的导航状态，不直接重绘——调用方（platform）负责触发 Invalidate。
func (p *JSPlugin) Navigate(page string, params map[string]any) {
	p.mu.Lock()
	p.page = page
	p.params = params
	p.mu.Unlock()
}

// GoHome 把插件重置回首页（切换插件或点击首页入口时调用）。
func (p *JSPlugin) GoHome() {
	p.mu.Lock()
	p.page = ""
	p.params = nil
	p.mu.Unlock()
}

// CurrentPage 返回当前子页名（空字符串表示首页）。
func (p *JSPlugin) CurrentPage() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.page
}

// View 渲染插件当前页：有 page 且导出 browse 时调用 browse({page, params})，
// 否则调用 home（没有 home 就调第一个导出的函数）。把返回值当 Page 的 JSON
// 解出来，交给 RenderPage。出错或没有页时渲染一个错误/空状态，绝不 panic。
func (p *JSPlugin) View(ctx *ui.Context, h *Host) ui.Element {
	// 记下本次渲染的 Host，供常驻运行时的 host.lang()/setting 读取。
	p.mu.Lock()
	p.curHost = h
	page := p.page
	params := p.params
	p.mu.Unlock()

	name, args := p.renderTarget(page, params)
	if name == "" {
		return renderEmpty(ctx, h, "插件没有导出任何页面函数")
	}
	raw, err := p.call(name, args)
	if err != nil {
		return renderEmpty(ctx, h, "插件页面出错："+err.Error())
	}
	var pg Page
	if err := json.Unmarshal(raw, &pg); err != nil {
		return renderEmpty(ctx, h, "插件返回的页面不是合法 JSON："+err.Error())
	}
	return RenderPage(ctx, h, &pg)
}

// renderTarget 决定这次重绘调用哪个导出、带什么参数：
//   - 有 page 且导出 browse：调用 browse，参数 { page, lang, ...params }；
//   - 否则调用首页函数（home 或兜底），参数 { lang }。
func (p *JSPlugin) renderTarget(page string, params map[string]any) (string, map[string]any) {
	args := map[string]any{"lang": langOfFromHost(p.curHost)}
	if page != "" && p.exports["browse"] {
		args["page"] = page
		// 展开 params 到顶层，插件既能用 params.page 也能用 params 里的其它键。
		for k, v := range params {
			args[k] = v
		}
		args["params"] = params
		return "browse", args
	}
	return p.homeExport(), args
}

// langOfFromHost 从 Host 取语言，nil 安全。
func langOfFromHost(h *Host) string {
	if h != nil && h.Lang != nil {
		if l := h.Lang(); l != "" {
			return l
		}
	}
	return "en"
}

// homeExport 选首页函数：优先 home，否则取导出的第一个（排序稳定）。
func (p *JSPlugin) homeExport() string {
	if p.exports["home"] {
		return "home"
	}
	// 没有 home 时挑一个确定性的名字，避免每次渲染随机换页。
	best := ""
	for name := range p.exports {
		if best == "" || name < best {
			best = name
		}
	}
	return best
}

// call 调用插件的导出函数 name，参数是 params（会转成 JS 对象），
// 返回值是 JSON.stringify 后的结果。运行时懒启动并常驻，用互斥锁串行化调用。
//
// 超时与 panic 处理：调用放在 goroutine 里执行，超时或 panic 都返回错误，
// 不拖垮平台。注意骨架阶段超时后不强制中断 goja，只是放弃等待，
// 正式版应使用 runtime.Interrupt 真正打断。
func (p *JSPlugin) call(name string, params map[string]any) (json.RawMessage, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if err := p.ensureRuntimeLocked(); err != nil {
		return nil, err
	}
	fnVal := p.rt.Get("__exports").ToObject(p.rt).Get(name)
	fn, ok := goja.AssertFunction(fnVal)
	if !ok {
		return nil, fmt.Errorf("plugin: 导出 %q 不是函数", name)
	}
	arg := p.rt.ToValue(params)

	type result struct {
		val goja.Value
		err error
	}
	done := make(chan result, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				done <- result{err: fmt.Errorf("JS 运行时崩溃：%v", r)}
			}
		}()
		v, err := fn(goja.Undefined(), arg)
		done <- result{val: v, err: err}
	}()

	select {
	case <-time.After(callTimeout):
		return nil, errors.New("插件调用超时")
	case r := <-done:
		if r.err != nil {
			return nil, fmt.Errorf("plugin: 调用 %q 失败：%w", name, r.err)
		}
		// JSON.stringify(result)；undefined 视为 null。
		str, err := p.stringifyLocked(r.val)
		if err != nil {
			return nil, err
		}
		return json.RawMessage(str), nil
	}
}

// stringifyLocked 用运行时里的 JSON.stringify 序列化结果。调用方需持有 p.mu。
func (p *JSPlugin) stringifyLocked(v goja.Value) (string, error) {
	if v == nil || goja.IsUndefined(v) {
		return "null", nil
	}
	jsonObj := p.rt.Get("JSON").ToObject(p.rt)
	strFn, ok := goja.AssertFunction(jsonObj.Get("stringify"))
	if !ok {
		return "", errors.New("plugin: 运行时没有 JSON.stringify")
	}
	out, err := strFn(goja.Undefined(), v)
	if err != nil {
		return "", err
	}
	if goja.IsUndefined(out) || out == nil {
		return "null", nil
	}
	return out.String(), nil
}

// ensureRuntimeLocked 首次调用时启动常驻运行时：装 host、执行入口、
// 把 exports 存到全局 __exports 供 call 取用。调用方需持有 p.mu。
func (p *JSPlugin) ensureRuntimeLocked() error {
	if p.rt != nil {
		return nil
	}
	src, err := os.ReadFile(filepath.Join(p.dir, p.main))
	if err != nil {
		return fmt.Errorf("plugin: 读入口脚本失败：%w", err)
	}
	rt := goja.New()
	p.installHost(rt, nil)

	const wrapperTemplate = `(function(exports, module, require, host){%s
;return (module.exports && Object.keys(module.exports).length) ? module.exports : (typeof exports !== "undefined" ? exports : module.exports);})`
	prog, err := goja.Compile(p.main, fmt.Sprintf(wrapperTemplate, string(src)), false)
	if err != nil {
		return fmt.Errorf("plugin: 编译入口脚本失败：%w", err)
	}
	v, err := rt.RunProgram(prog)
	if err != nil {
		return fmt.Errorf("plugin: 执行入口脚本失败：%w", err)
	}
	fn, ok := goja.AssertFunction(v)
	if !ok {
		return errors.New("plugin: 入口脚本外壳未返回函数")
	}
	exportsObj := rt.NewObject()
	moduleObj := rt.NewObject()
	_ = moduleObj.Set("exports", exportsObj)
	requireFn := func(goja.FunctionCall) goja.Value { return goja.Undefined() }
	ret, err := fn(goja.Undefined(), exportsObj, moduleObj, rt.ToValue(requireFn), rt.ToValue(p.hostMap(rt, nil)))
	if err != nil {
		return fmt.Errorf("plugin: 执行入口脚本失败：%w", err)
	}
	// 约定 exports = module.exports；脚本也可能整体替换 module.exports。
	_ = rt.Set("__exports", ret)

	p.rt = rt
	p.jsMain = fn
	return nil
}

// installHost 往运行时里装一个全局 host 对象（值由 hostMap 给出）。
func (p *JSPlugin) installHost(rt *goja.Runtime, _ *Host) {
	_ = rt.Set("host", p.hostMap(rt, nil))
}

// hostMap 构造暴露给 JS 的 host 对象：storage（get/set/remove）、
// setting(key)、log、lang。它是 JS 侧访问平台服务（存储、设置）的唯一入口。
//
// h 是可选的当前 Host；为 nil 时（探针运行时）用插件自身的存储与空设置。
func (p *JSPlugin) hostMap(rt *goja.Runtime, h *Host) map[string]any {
	// 运行时里装的 host 是常驻的：语言和设置取调用时记下的 curHost，
	// 这样每次渲染都能反映最新的 Host。
	src := h
	if src == nil {
		src = p.curHost
	}
	kv := p.kv
	settings := map[string]string{}
	lang := "en"
	if src != nil {
		if src.Storage != nil {
			kv = src.Storage
		}
		if src.Settings != nil {
			settings = src.Settings
		}
		if src.Lang != nil {
			if l := src.Lang(); l != "" {
				lang = l
			}
		}
	}
	return map[string]any{
		"storage": map[string]any{
			"get": func(key string) any {
				v, ok := kv.Get(key)
				if !ok {
					return nil
				}
				return v
			},
			"set": func(key string, value any) bool {
				return kv.Set(key, value) == nil
			},
			"remove": func(key string) bool {
				return kv.Remove(key) == nil
			},
		},
		"setting": func(key string) string {
			return settings[key]
		},
		"t": func(text string) string {
			if src != nil && src.T != nil {
				return src.T(text)
			}
			if p.curHost != nil && p.curHost.T != nil {
				return p.curHost.T(text)
			}
			return text
		},
		"exec":   p.execMap(),
		"fs":     p.fsMap(),
		"dialog": p.dialogMap(),
		"log": func(args ...any) {
			if h != nil && h.Log != nil {
				h.Log(args...)
			}
		},
		"lang": func() string {
			if c := p.curHost; c != nil && c.Lang != nil {
				if l := c.Lang(); l != "" {
					return l
				}
			}
			return lang
		},
	}
}

// langOf 从 Host 取当前语言，没有则返回 "en"。
func langOf(h *Host) string {
	if h != nil && h.Lang != nil {
		if l := h.Lang(); l != "" {
			return l
		}
	}
	return "en"
}
