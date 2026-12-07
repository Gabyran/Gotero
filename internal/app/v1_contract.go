package app

// MyGo 1.0 共享约定（PRD-0011 Wave 2–4 照这里用，改动先改本文件）。
//
// 共享状态：全部在 a.sig() 里，逻辑代码用 Peek()，视图里用 Get() 或直接把 Signal 交给控件。
// &App{} 零值可用，默认 nav="lib"、sideW=sidebarDefaultW、detailW=380。
//
//	nav      *ui.Signal[string]              当前主区域
//	sideW    *ui.Signal[float32]             侧栏宽
//	detailW  *ui.Signal[float32]             右栏宽
//	cur      *ui.Signal[scope]               当前范围，只经 selectScope 写
//	colls    *ui.Signal[[]store.Collection]  每次 Set 都通知
//	tags     *ui.Signal[[]string]            每次 Set 都通知
//	counts   *ui.Signal[libCounts]           全部/回收站/未分类/重复
//	items    *ui.Signal[[]store.Row]         每次 Set 都通知，只经 setItems 写
//	selID    *ui.Signal[int64]               选中条目
//	detail   *ui.Signal[*store.Detail]       每次 Set 都通知，原地改完要再 Set 一次
//	query    *ui.Signal[string]              列表过滤词
//	cmdQuery *ui.Signal[string]              命令面板输入
//	status   *ui.Signal[string]              状态栏，只经 setStatus 写；a.status 留给非界面代码读
//	connMsg  *ui.Signal[string]              本地连接服务状态
//	updateRev *ui.Signal[int]                更新器状态变了，只经 notifyAboutUpdate 写（走 onUI）；视图里读 a.updateSnap()
//	langRev  *ui.Signal[int]                 界面语言换了，只经 applyLanguage 写
//	lookRev  *ui.Signal[int]                 主题色/字号/行高换了，只经 restyle 写
//	prefsRev *ui.Signal[int]                 偏好从界面外被改了，只经 prefsChanged 写
//
// 只属于一个模块的状态放进该模块自己的 <module>State，不往 App 上加字段。
//
// 线程：Signal 只能在界面线程写。
//
//	a.onUI(fn)    后台 goroutine 回界面线程
//	a.syncUI(fn)  界面线程和后台都可能进来的入口用；没有主窗口（测试）时当场执行
//
// 每个窗口的根视图开头照这个顺序写：
//
//	a.useTheme()               // 页边主题，跟着 lookRev 重套
//	a.langScope(func() { … })  // 里面可以直接用 tr()，换语言时整块重建
//
// langScope 只给换语言用。别的状态一律走 Signal 绑定、ui.Show、ui.For，不许拿它当整窗重画。
//
// 颜色：
//
//	margin(t)    按主题取一组定值，用在 Draw 回调和要拿具体色值做运算的地方
//	marginStyle  同一组颜色的明暗成对版本，直接写进样式，跟着窗口明暗走
//	s.Palette.X  主题自带的颜色
//
// s.LightDark 全进程最多 224 对，只在包级变量里建，别在视图函数里现造。
// BaseStyle 里的间距按 Spacing 4 写，会跟主题的 Spacing 缩放；Style 里的不缩放。
//
// 动效（ADR-0008）：
//
//	hoverFade(hover ...s.Attr) s.Attr   悬停立刻变，移出 150ms 淡回
//	motionOverlay                       浮层进出场：spring(2500,100,1)、0.98 缩放、淡入淡出
//	marginDialog(open *ui.Signal[bool], dim float32, fn func(back, panel ui.Element))
//	marginModal(open *ui.Signal[bool], fn func())
//	marginAlert(open *ui.Signal[bool], title, message string, buttons ...ui.AlertButton)
//	marginAlertWith(open *ui.Signal[bool], title, message func() string, buttons ...ui.AlertButton)
//	marginPopoverBase(anchor ui.Element, open *ui.Signal[bool], fn func(panel ui.Element), place ...ui.Placement)
//	marginPopover(anchor ui.Element, open *ui.Signal[bool], fn func())
//	marginSelect(selected *ui.Signal[string], options []string | func() []string) ui.Element
//	marginToolbarSelect(selected *ui.Signal[string], options []string | func() []string) ui.Element
//
// 提示框的结果走各按钮的 OnClick；按 Esc 只关闭，不触发任何按钮。
//
// 设置页零件（settings_kit.go）：
//
//	a.settingsHead(title, desc string)
//	a.settingsCap(title string, extra func())
//	a.settingsCard(rows func())
//	a.settingsRowSep()
//	a.settingsRowText(label, desc string) ui.Element
//	a.settingsRow(label, desc string, control func())
//	a.settingsSwitchRow(label, desc string, v *ui.Signal[bool], onChange func(on bool)) ui.Element
//	a.settingsStackRow(label, desc string, body func())
//
// 测试（v1_tester_test.go）：
//
//	newV1Tester(t, view, w, h)   结束时自动查 Untracked / StaticEffects / OwnedWrites 都为空
//	assertTesterClean(t, tt)
//	newV1App(t)                  带临时库的 *App；reopenV1App(t, a) 关库重开
//	drainV1UI(a)                 把 onUI 排队的回调在测试线程跑完，之后再 tt.Frame()
//
// Tester 的时钟：Advance(d) 实际走 d+16ms，Click / Key / MoveTo 各走 16ms。

import (
	"gotero/internal/store"

	"github.com/egoist/mygo/ui"
)

type libCounts struct {
	all, trash, unfiled, dup int
}

type appSignals struct {
	nav       *ui.Signal[string]
	sideW     *ui.Signal[float32]
	detailW   *ui.Signal[float32]
	cur       *ui.Signal[scope]
	colls     *ui.Signal[[]store.Collection]
	tags      *ui.Signal[[]string]
	counts    *ui.Signal[libCounts]
	items     *ui.Signal[[]store.Row]
	selID     *ui.Signal[int64]
	detail    *ui.Signal[*store.Detail]
	query     *ui.Signal[string]
	cmdQuery  *ui.Signal[string]
	status    *ui.Signal[string]
	connMsg   *ui.Signal[string]
	updateRev *ui.Signal[int]
	langRev   *ui.Signal[int]
	lookRev   *ui.Signal[int]
	prefsRev  *ui.Signal[int]
}

func (a *App) sig() *appSignals {
	a.sigOnce.Do(func() {
		a.sigs = &appSignals{
			nav:       ui.NewSignal("lib"),
			sideW:     ui.NewSignal[float32](sidebarDefaultW),
			detailW:   ui.NewSignal[float32](380),
			cur:       ui.NewSignal(scope{}),
			colls:     ui.NewSignalFunc[[]store.Collection](nil, nil),
			tags:      ui.NewSignalFunc[[]string](nil, nil),
			counts:    ui.NewSignal(libCounts{}),
			items:     ui.NewSignalFunc[[]store.Row](nil, nil),
			selID:     ui.NewSignal[int64](0),
			detail:    ui.NewSignalFunc[*store.Detail](nil, nil),
			query:     ui.NewSignal(""),
			cmdQuery:  ui.NewSignal(""),
			status:    ui.NewSignal(""),
			connMsg:   ui.NewSignal(""),
			updateRev: ui.NewSignal(0),
			langRev:   ui.NewSignal(0),
			lookRev:   ui.NewSignal(0),
			prefsRev:  ui.NewSignal(0),
		}
	})
	return a.sigs
}

func (a *App) syncUI(fn func()) {
	if a.win != nil {
		a.win.Update(fn)
		return
	}
	fn()
}

func bumpRev(rev *ui.Signal[int]) {
	rev.Set(rev.Peek() + 1)
}

func (a *App) restyle() {
	bumpRev(a.sig().lookRev)
}

func (a *App) prefsChanged() {
	bumpRev(a.sig().prefsRev)
}

func (a *App) useTheme() {
	c := ui.Current()
	ui.Watch(a.sig().lookRev.Get, func(int, int) {
		c.SetThemes(a.styledTheme(ui.LightTheme()), a.styledTheme(ui.DarkTheme()))
	})
}

func (a *App) langScope(fn func()) {
	ui.DynamicOn(a.sig().langRev.Get, func(int) { fn() })
}
