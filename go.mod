module toolbox

go 1.27.3

require (
	github.com/Kodecable/crosspty v1.2.0
	github.com/dop251/goja v0.0.0-20261110204830-f493a2b600d6
	github.com/ebitengine/purego v0.11.1
	github.com/egoist/mygo v0.7.3
	github.com/vivaui/viva v0.0.0
	golang.org/x/image v0.46.0
	golang.org/x/net v0.59.0
)

require (
	github.com/creack/pty v1.1.24 // indirect
	github.com/dlclark/regexp2/v2 v2.11.0 // indirect
	github.com/go-sourcemap/sourcemap v2.1.3+incompatible // indirect
	github.com/go-text/typesetting v0.3.5 // indirect
	github.com/google/pprof v0.0.0-20230207041349-798e818bf904 // indirect
	golang.org/x/sys v0.48.0 // indirect
	golang.org/x/text v0.43.0 // indirect
)

tool github.com/egoist/mygo/cmd/mygo

// 内置了一份打过补丁的 mygo：让每个 session（每个聊天）能单独走代理。
// 补丁说明见 third_party/mygo/PATCH.md。
replace github.com/egoist/mygo => ./third_party/mygo

// 只提供 VT 模拟器（plugins/composeManage/vt）需要的 gfx 键类型，
// 这样抄来的 term 包不用改一行源码。
replace github.com/vivaui/viva => ./third_party/viva
