package xpi

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"
)

//go:embed shim*.js
var shimFS embed.FS

const jsTurnLimit = 30 * time.Second

type timer struct {
	id   int64
	due  time.Time
	fn   goja.Callable
	args []goja.Value
}

type Plugin struct {
	id               string
	name             string
	version          string
	strictMinVersion string
	strictMaxVersion string
	rootURI          string
	arch             *archive
	lib              Library
	prefs            *prefs

	rt   *goja.Runtime
	jobs chan func()
	wake chan struct{}
	done chan struct{}

	closeOnce sync.Once

	dataDir string
	uiFn    func() UI

	mu       sync.Mutex
	missing  map[string]bool
	reg      Registrations
	logs     []string
	pending  []func()
	timers   []*timer
	timerSeq int64

	bootstrapped bool
	started      bool
	inStartup    bool
	uiReadySeen  bool
}

func Open(p string, lib Library, prefsPath string) (*Plugin, error) {
	if lib == nil {
		return nil, errors.New("xpi: 缺少 Library")
	}
	a, err := openArchive(p)
	if err != nil {
		return nil, err
	}
	src, ok := a.resolve("manifest.json")
	if !ok {
		return nil, fmt.Errorf("xpi: %s 缺少 manifest.json", p)
	}
	var m manifestFile
	if err := json.Unmarshal([]byte(src), &m); err != nil {
		return nil, fmt.Errorf("xpi: 解析 manifest.json 失败：%w", err)
	}
	target := m.zoteroTarget()
	id := target.ID
	if id == "" {
		return nil, fmt.Errorf("xpi: %s 的 manifest.json 没有 applications.zotero.id", p)
	}
	version := target.Version
	if version == "" {
		version = m.Version
	}
	name := m.Name
	if name == "" || strings.HasPrefix(name, "__MSG_") {
		name = id
	}
	pl := &Plugin{
		id:               id,
		name:             name,
		version:          version,
		strictMinVersion: strings.TrimSpace(target.StrictMinVersion),
		strictMaxVersion: strings.TrimSpace(target.StrictMaxVersion),
		rootURI:          schemePrefix + id + "/",
		arch:             a,
		lib:              lib,
		prefs:            newPrefs(a, prefsPath),
		missing:          map[string]bool{},
		jobs:             make(chan func()),
		wake:             make(chan struct{}, 1),
		done:             make(chan struct{}),
		dataDir:          pluginDataDir(prefsPath, id),
	}
	if err := pl.initRuntime(); err != nil {
		return nil, err
	}
	go pl.serve()
	return pl, nil
}

type compiledShim struct {
	name string
	prg  *goja.Program
}

var (
	shimProgramsOnce sync.Once
	shimPrograms     []compiledShim
	shimProgramsErr  error
)

func loadShimPrograms() ([]compiledShim, error) {
	shimProgramsOnce.Do(func() {
		names, err := shimFiles()
		if err != nil {
			shimProgramsErr = err
			return
		}
		progs := make([]compiledShim, 0, len(names))
		for _, name := range names {
			src, err := shimFS.ReadFile(name)
			if err != nil {
				shimProgramsErr = fmt.Errorf("xpi: 读取 %s 失败：%w", name, err)
				return
			}
			prg, err := goja.CompileCompact(name, string(src), false)
			if err != nil {
				shimProgramsErr = fmt.Errorf("xpi: 加载 %s 失败：%w", name, err)
				return
			}
			progs = append(progs, compiledShim{name: name, prg: prg})
		}
		shimPrograms = progs
	})
	return shimPrograms, shimProgramsErr
}

func (p *Plugin) initRuntime() error {
	rt := goja.New()
	p.rt = rt
	p.installHost()
	progs, err := loadShimPrograms()
	if err != nil {
		return err
	}
	for _, s := range progs {
		if _, err := rt.RunProgram(s.prg); err != nil {
			return fmt.Errorf("xpi: 加载 %s 失败：%w", s.name, jsError(err))
		}
	}
	g := rt.GlobalObject()
	g.Delete("__host")
	g.Delete("__xpiInternals")
	return nil
}

func shimFiles() ([]string, error) {
	entries, err := shimFS.ReadDir(".")
	if err != nil {
		return nil, fmt.Errorf("xpi: 列出 shim 失败：%w", err)
	}
	var pre, post []string
	for _, e := range entries {
		switch name := e.Name(); {
		case strings.HasPrefix(name, "shim_pre_"):
			pre = append(pre, name)
		case strings.HasPrefix(name, "shim_post_"):
			post = append(post, name)
		}
	}
	sort.Strings(pre)
	sort.Strings(post)
	out := append(pre, "shim.js")
	return append(out, post...), nil
}

func pluginDataDir(prefsPath, id string) string {
	base := filepath.Join(os.TempDir(), "gotero-xpi")
	if prefsPath != "" {
		base = filepath.Dir(filepath.Dir(prefsPath))
	}
	return filepath.Join(base, "data", url.PathEscape(id))
}

func (p *Plugin) DataDir() string {
	os.MkdirAll(p.dataDir, 0o755)
	return p.dataDir
}

func (p *Plugin) UI() UI {
	if p.uiFn != nil {
		if ui := p.uiFn(); ui != nil {
			return ui
		}
	}
	return noUI{}
}

func (p *Plugin) serve() {
	for {
		p.runTurn(func() { p.runPending() })
		var due <-chan time.Time
		var tm *time.Timer
		if t := p.nextTimer(); t != nil {
			tm = time.NewTimer(time.Until(t.due))
			due = tm.C
		}
		select {
		case fn := <-p.jobs:
			p.guard(fn)
		case <-p.wake:
		case <-due:
			if t := p.nextTimer(); t != nil && !t.due.After(time.Now()) {
				p.runTurn(func() { p.runTimer(t) })
			}
		case <-p.done:
			if tm != nil {
				tm.Stop()
			}
			return
		}
		if tm != nil {
			tm.Stop()
		}
	}
}

func (p *Plugin) guard(fn func()) {
	defer func() {
		if r := recover(); r != nil {
			p.mu.Lock()
			p.logs = append(p.logs, "error: "+panicText(r))
			p.mu.Unlock()
		}
	}()
	fn()
}

func (p *Plugin) runTurn(fn func()) {
	ctx, cancel := context.WithTimeout(context.Background(), jsTurnLimit)
	defer cancel()
	stop := p.watchDeadline(ctx)
	defer stop()
	p.guard(fn)
}

func (p *Plugin) enqueue(fn func()) {
	p.mu.Lock()
	p.pending = append(p.pending, fn)
	p.mu.Unlock()
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

func (p *Plugin) runPending() bool {
	p.mu.Lock()
	list := p.pending
	p.pending = nil
	p.mu.Unlock()
	for _, fn := range list {
		p.guard(fn)
	}
	return len(list) > 0
}

func (p *Plugin) async(work func() (any, error)) goja.Value {
	pr, resolve, reject := p.rt.NewPromise()
	go func() {
		v, err := safeWork(work)
		p.enqueue(func() {
			if err != nil {
				e, nerr := p.rt.New(p.rt.Get("Error"), p.rt.ToValue(err.Error()))
				if nerr != nil {
					reject(err.Error())
					return
				}
				reject(e)
				return
			}
			if b, ok := v.([]byte); ok {
				resolve(p.rt.NewArrayBuffer(b))
				return
			}
			resolve(v)
		})
	}()
	return p.rt.ToValue(pr)
}

func safeWork(work func() (any, error)) (v any, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = panicError(r)
		}
	}()
	return work()
}

func panicText(v any) string {
	return "xpi: 插件内部错误：" + fmt.Sprint(v)
}

func panicError(v any) error {
	return errors.New(panicText(v))
}

func (p *Plugin) postCtx(ctx context.Context, fn func() error) error {
	ch := make(chan error, 1)
	job := func() {
		defer func() {
			if r := recover(); r != nil {
				ch <- panicError(r)
			}
		}()
		ch <- fn()
	}
	select {
	case p.jobs <- job:
	case <-ctx.Done():
		return ctx.Err()
	case <-p.done:
		return errors.New("xpi: 插件已停止")
	}
	select {
	case err := <-ch:
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-p.done:
		return errors.New("xpi: 插件已停止")
	}
}

func (p *Plugin) postValue(ctx context.Context, fn func() (any, error)) (any, error) {
	type result struct {
		v   any
		err error
	}
	ch := make(chan result, 1)
	job := func() {
		defer func() {
			if r := recover(); r != nil {
				ch <- result{nil, panicError(r)}
			}
		}()
		stop := p.watchDeadline(ctx)
		defer stop()
		v, err := fn()
		ch <- result{v, err}
	}
	select {
	case p.jobs <- job:
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-p.done:
		return nil, errors.New("xpi: 插件已停止")
	}
	select {
	case r := <-ch:
		return r.v, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-p.done:
		return nil, errors.New("xpi: 插件已停止")
	}
}

func (p *Plugin) Startup(ctx context.Context) error {
	return p.postCtx(ctx, func() error {
		stop := p.watchDeadline(ctx)
		defer stop()
		if p.started {
			return errors.New("xpi: 插件已启动")
		}
		if !p.bootstrapped {
			if err := p.runBootstrap(); err != nil {
				return err
			}
			p.bootstrapped = true
		}
		p.inStartup, p.uiReadySeen = true, false
		err := p.callHook(ctx, "startup", true, p.bootArg(), p.rt.ToValue(1))
		p.inStartup = false
		if err != nil {
			return err
		}
		if !p.uiReadySeen {
			if err := p.callHook(ctx, "onMainWindowLoad", false, p.windowArg(), p.rt.ToValue(9)); err != nil {
				return err
			}
			if err := p.callHook(ctx, "onLibraryViewLoad", false, p.libraryViewArg(), p.rt.ToValue(9)); err != nil {
				return err
			}
		}
		p.started = true
		return nil
	})
}

func (p *Plugin) Shutdown(ctx context.Context) error {
	return p.shutdown(ctx, false)
}

func (p *Plugin) Quit(ctx context.Context) error {
	return p.shutdown(ctx, true)
}

func (p *Plugin) shutdown(ctx context.Context, quit bool) error {
	return p.postCtx(ctx, func() error {
		stop := p.watchDeadline(ctx)
		defer stop()
		reason := int64(4)
		if quit {
			reason = 2
			if err := p.callHook(ctx, "onLibraryViewUnload", false, p.libraryViewArg(), p.rt.ToValue(10)); err != nil {
				p.logError(err.Error())
			}
			if err := p.callHook(ctx, "onMainWindowUnload", false, p.windowArg(), p.rt.ToValue(10)); err != nil {
				p.logError(err.Error())
			}
		}
		if err := p.callHook(ctx, "shutdown", false, p.bootArg(), p.rt.ToValue(reason)); err != nil {
			return err
		}
		p.started = false
		p.timers = nil
		return nil
	})
}

func (p *Plugin) Registrations() Registrations {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.reg.clone()
}

func (p *Plugin) Missing() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]string, 0, len(p.missing))
	for k := range p.missing {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (p *Plugin) Logs() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.logs...)
}

func (p *Plugin) runBootstrap() error {
	src, err := p.arch.read(p.rootURI + "bootstrap.js")
	if err != nil {
		return err
	}
	prg, err := goja.CompileCompact("bootstrap.js", src, false)
	if err != nil {
		return fmt.Errorf("xpi: bootstrap.js 语法错误：%w", err)
	}
	if _, err := p.rt.RunProgram(prg); err != nil {
		return fmt.Errorf("xpi: 执行 bootstrap.js 失败：%w", jsError(err))
	}
	return nil
}

func (p *Plugin) callHook(ctx context.Context, name string, required bool, args ...goja.Value) error {
	v := p.rt.Get(name)
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		if required {
			return fmt.Errorf("xpi: bootstrap.js 未定义 %s", name)
		}
		return nil
	}
	fn, ok := goja.AssertFunction(v)
	if !ok {
		return fmt.Errorf("xpi: bootstrap.js 的 %s 不是函数", name)
	}
	res, err := fn(goja.Undefined(), args...)
	if err != nil {
		return fmt.Errorf("xpi: %s 失败：%w", name, jsError(err))
	}
	if err := p.await(ctx, res); err != nil {
		return fmt.Errorf("xpi: %s 失败：%w", name, err)
	}
	return nil
}

func (p *Plugin) bootArg() *goja.Object {
	o := p.rt.NewObject()
	o.Set("id", p.id)
	o.Set("version", p.version)
	ru := p.rt.NewObject()
	ru.Set("spec", p.rootURI)
	o.Set("resourceURI", ru)
	o.Set("rootURI", p.rootURI)
	return o
}

func (p *Plugin) windowArg() *goja.Object {
	o := p.rt.NewObject()
	o.Set("window", p.rt.Get("window"))
	return o
}

func (p *Plugin) libraryViewArg() *goja.Object {
	o := p.rt.NewObject()
	winVal := p.rt.Get("window")
	o.Set("window", winVal)
	var lvVal goja.Value = goja.Undefined()
	if winObj, ok := winVal.(*goja.Object); ok && winObj != nil {
		if paneVal := winObj.Get("ZoteroPane"); paneVal != nil && !goja.IsUndefined(paneVal) && !goja.IsNull(paneVal) {
			if paneObj := paneVal.ToObject(p.rt); paneObj != nil {
				lvVal = paneObj.Get("libraryView")
			}
		}
	}
	o.Set("libraryView", lvVal)
	return o
}

func (p *Plugin) await(ctx context.Context, v goja.Value) error {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return nil
	}
	pr, ok := v.Export().(*goja.Promise)
	if !ok {
		return nil
	}
	for {
		switch pr.State() {
		case goja.PromiseStateFulfilled:
			return nil
		case goja.PromiseStateRejected:
			return rejectedError(pr.Result())
		}
		if err := p.tick(ctx); err != nil {
			return err
		}
	}
}

func (p *Plugin) tick(ctx context.Context) error {
	if p.runPending() {
		return nil
	}
	t := p.nextTimer()
	now := time.Now()
	if t != nil && !t.due.After(now) {
		p.runTimer(t)
		return nil
	}
	d := time.Hour
	if t != nil {
		d = t.due.Sub(now)
	}
	tm := time.NewTimer(d)
	defer tm.Stop()
	select {
	case <-tm.C:
		return nil
	case <-p.wake:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-p.done:
		return errors.New("xpi: 插件已停止")
	}
}

func (p *Plugin) nextTimer() *timer {
	var best *timer
	for _, t := range p.timers {
		if best == nil || t.due.Before(best.due) {
			best = t
		}
	}
	return best
}

func (p *Plugin) runTimer(t *timer) {
	p.removeTimer(t.id)
	if _, err := t.fn(goja.Undefined(), t.args...); err != nil {
		p.mu.Lock()
		p.logs = append(p.logs, "error: "+jsError(err).Error())
		p.mu.Unlock()
	}
}

func (p *Plugin) addTimer(fn goja.Callable, ms float64, args []goja.Value) int64 {
	p.timerSeq++
	id := p.timerSeq
	p.timers = append(p.timers, &timer{id: id, due: time.Now().Add(time.Duration(ms) * time.Millisecond), fn: fn, args: args})
	return id
}

func (p *Plugin) removeTimer(id int64) {
	for i, t := range p.timers {
		if t.id == id {
			p.timers = append(p.timers[:i], p.timers[i+1:]...)
			return
		}
	}
}

func (p *Plugin) watchDeadline(ctx context.Context) func() {
	dl, ok := ctx.Deadline()
	if !ok {
		return func() {}
	}
	t := time.AfterFunc(time.Until(dl), func() {
		p.rt.Interrupt(ctx.Err())
	})
	return func() {
		if t.Stop() {
			return
		}
		p.rt.ClearInterrupt()
	}
}

func (p *Plugin) ID() string      { return p.id }
func (p *Plugin) Name() string    { return p.name }
func (p *Plugin) Version() string { return p.version }

func (p *Plugin) Close() {
	p.closeOnce.Do(func() {
		close(p.done)
		p.rt.Interrupt(errors.New("xpi: 插件已停止"))
	})
}

func (p *Plugin) Column(i int) (string, func(itemID int64) (string, error)) {
	var key string
	keyCtx, cancelKey := context.WithTimeout(context.Background(), 2*time.Second)
	v, err := p.postValue(keyCtx, func() (any, error) {
		return p.callXPI("columnDataKey", i)
	})
	cancelKey()
	if err == nil {
		if s, ok := v.(string); ok {
			key = s
		}
	}
	return key, func(itemID int64) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		defer cancel()
		v, err := p.postValue(ctx, func() (any, error) {
			return p.callXPI("columnValue", i, itemID)
		})
		if err != nil {
			return "", err
		}
		s, _ := v.(string)
		return s, nil
	}
}

func (p *Plugin) callXPI(method string, args ...any) (any, error) {
	xpi := p.rt.Get("__xpi")
	if xpi == nil || goja.IsUndefined(xpi) {
		return nil, errors.New("xpi: shim 未提供 __xpi")
	}
	obj := xpi.ToObject(p.rt)
	fn, ok := goja.AssertFunction(obj.Get(method))
	if !ok {
		return nil, fmt.Errorf("xpi: __xpi.%s 不存在", method)
	}
	vals := make([]goja.Value, len(args))
	for i, a := range args {
		vals[i] = p.rt.ToValue(a)
	}
	res, err := fn(obj, vals...)
	if err != nil {
		return nil, jsError(err)
	}
	if res == nil || goja.IsUndefined(res) {
		return "", nil
	}
	return res.String(), nil
}

func rejectedError(v goja.Value) error {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return errors.New("xpi: promise 被拒绝")
	}
	return errors.New(valueText(v))
}

func jsError(err error) error {
	if err == nil {
		return nil
	}
	var interrupted *goja.InterruptedError
	if errors.As(err, &interrupted) {
		if v := interrupted.Value(); v != nil {
			if e, ok := v.(error); ok {
				return e
			}
			return errors.New(fmt.Sprint(v))
		}
		return fmt.Errorf("xpi: 执行被中断：%w", err)
	}
	var ex *goja.Exception
	if errors.As(err, &ex) {
		return errors.New(exceptionText(ex))
	}
	return err
}

func exceptionText(ex *goja.Exception) string {
	val := ex.Value()
	if val == nil || goja.IsUndefined(val) || goja.IsNull(val) {
		return ex.String()
	}
	return valueText(val)
}

func valueText(v goja.Value) string {
	o, ok := v.(*goja.Object)
	if !ok {
		return v.String()
	}
	name := propText(o, "name")
	msg := propText(o, "message")
	text := msg
	if name != "" && msg != "" && !strings.HasPrefix(msg, name+": ") {
		text = name + ": " + msg
	}
	if text == "" {
		text = v.String()
	}
	stack := propText(o, "stack")
	if stack != "" {
		if strings.HasPrefix(stack, name) {
			return stack
		}
		return text + "\n" + stack
	}
	return text
}

func propText(o *goja.Object, name string) string {
	v := o.Get(name)
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return ""
	}
	return v.String()
}
