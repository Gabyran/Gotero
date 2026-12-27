package xpi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"time"
)

var managerStartTimeout = 15 * time.Second

const (
	stateStarting = "starting"
	stateRunning  = "running"
	stateOff      = "off"
	stateFailed   = "failed"
)

var errNotZotero = errors.New("这不是 Zotero 插件")

type PluginInfo struct {
	ID               string
	Name             string
	Version          string
	StrictMinVersion string
	StrictMaxVersion string
	IsCompatible     bool
	Description      string
	Author           string
	Homepage         string
	File             string
	FileSize         int64
	Enabled          bool
	State            string
	Err              string
	Missing          []string
	Reg              Registrations
}

type pluginEntry struct {
	file             string
	fileSize         int64
	id               string
	name             string
	version          string
	strictMinVersion string
	strictMaxVersion string
	description      string
	author           string
	homepage         string
	state            string
	err              string
	missing          []string
	reg              Registrations
	plugin           *Plugin
}

type Manager struct {
	dir      string
	lib      Library
	mu       sync.Mutex
	entries  []*pluginEntry
	disabled map[string]bool
	onChange func()
	ui       UI
}

type managerState struct {
	Disabled []string `json:"disabled"`
}

func NewManager(dir string, lib Library) (*Manager, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("xpi: 创建插件目录失败：%w", err)
	}
	m := &Manager{dir: dir, lib: lib, disabled: map[string]bool{}}
	m.loadState()
	return m, nil
}

func (m *Manager) statePath() string {
	return filepath.Join(m.dir, "state.json")
}

func (m *Manager) open(file, id string) (*Plugin, error) {
	p, err := Open(file, m.lib, m.prefsPath(id))
	if err != nil {
		return nil, err
	}
	p.uiFn = m.currentUI
	return p, nil
}

func (m *Manager) SetUI(ui UI) {
	m.mu.Lock()
	m.ui = ui
	m.mu.Unlock()
}

func (m *Manager) currentUI() UI {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ui
}

func (m *Manager) running() []*Plugin {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*Plugin
	for _, e := range m.entries {
		if e.plugin != nil && e.state == stateRunning {
			out = append(out, e.plugin)
		}
	}
	return out
}

func (m *Manager) prefsPath(id string) string {
	return filepath.Join(m.dir, "prefs", url.PathEscape(id)+".json")
}

func (m *Manager) loadState() {
	b, err := os.ReadFile(m.statePath())
	if err != nil {
		return
	}
	var s managerState
	if json.Unmarshal(b, &s) != nil {
		return
	}
	for _, id := range s.Disabled {
		if id != "" {
			m.disabled[id] = true
		}
	}
}

func (m *Manager) saveState() error {
	m.mu.Lock()
	ids := make([]string, 0, len(m.disabled))
	for id := range m.disabled {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	sort.Strings(ids)
	b, err := json.MarshalIndent(managerState{Disabled: ids}, "", "  ")
	if err != nil {
		return err
	}
	p := m.statePath()
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func (m *Manager) notifyChange() {
	m.mu.Lock()
	fn := m.onChange
	m.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func (m *Manager) OnChange(fn func()) {
	m.mu.Lock()
	m.onChange = fn
	m.mu.Unlock()
}

func (m *Manager) findLocked(id string) *pluginEntry {
	for _, e := range m.entries {
		if e.id == id {
			return e
		}
	}
	return nil
}

func (m *Manager) removeLocked(id string) *pluginEntry {
	for i, e := range m.entries {
		if e.id == id {
			m.entries = append(m.entries[:i], m.entries[i+1:]...)
			return e
		}
	}
	return nil
}

func (m *Manager) setState(e *pluginEntry, state, errText string) {
	m.mu.Lock()
	e.state = state
	e.err = errText
	m.mu.Unlock()
	m.snapshot(e)
	m.notifyChange()
}

func (m *Manager) snapshot(e *pluginEntry) {
	m.mu.Lock()
	p := e.plugin
	m.mu.Unlock()
	if p == nil {
		return
	}
	name := p.Name()
	version := p.Version()
	missing := p.Missing()
	reg := p.Registrations()
	m.mu.Lock()
	e.name = name
	e.version = version
	e.missing = missing
	e.reg = reg
	m.mu.Unlock()
}

func (m *Manager) setFailed(e *pluginEntry, err error) {
	text := ""
	if err != nil {
		text = err.Error()
	}
	m.setState(e, stateFailed, text)
	m.mu.Lock()
	p := e.plugin
	e.plugin = nil
	m.mu.Unlock()
	if p != nil {
		p.Close()
	}
}

func (m *Manager) pluginInfo(id string) PluginInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, e := range m.entries {
		if e.id == id {
			return m.infoLocked(e)
		}
	}
	return PluginInfo{ID: id}
}

func (m *Manager) infoLocked(e *pluginEntry) PluginInfo {
	info := PluginInfo{
		ID:               e.id,
		Name:             e.name,
		Version:          e.version,
		StrictMinVersion: e.strictMinVersion,
		StrictMaxVersion: e.strictMaxVersion,
		IsCompatible:     IsVersionCompatible(e.strictMinVersion, e.strictMaxVersion, "11.0"),
		Description:      e.description,
		Author:           e.author,
		Homepage:         e.homepage,
		File:             e.file,
		FileSize:         e.fileSize,
		Enabled:          !m.disabled[e.id],
		State:            e.state,
		Err:              e.err,
	}
	if e.plugin != nil {
		info.Name = e.plugin.Name()
		info.Version = e.plugin.Version()
		info.StrictMinVersion = e.plugin.strictMinVersion
		info.StrictMaxVersion = e.plugin.strictMaxVersion
		info.IsCompatible = IsVersionCompatible(info.StrictMinVersion, info.StrictMaxVersion, "11.0")
		info.Missing = e.plugin.Missing()
		info.Reg = e.plugin.Registrations()
		return info
	}
	info.Missing = append([]string{}, e.missing...)
	info.Reg = e.reg.clone()
	return info
}

func (m *Manager) Plugins() []PluginInfo {
	m.mu.Lock()
	out := make([]PluginInfo, 0, len(m.entries))
	for _, e := range m.entries {
		out = append(out, m.infoLocked(e))
	}
	m.mu.Unlock()
	sort.Slice(out, func(i, j int) bool {
		a := strings.ToLower(out[i].Name)
		b := strings.ToLower(out[j].Name)
		if a == b {
			return out[i].ID < out[j].ID
		}
		return a < b
	})
	return out
}

func (m *Manager) Plugin(id string) (*Plugin, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, e := range m.entries {
		if e.id == id && e.state == stateRunning && e.plugin != nil {
			return e.plugin, true
		}
	}
	return nil, false
}

func (m *Manager) StartAll() {
	var todo []*pluginEntry
	m.mu.Lock()
	for _, file := range listXPIs(m.dir) {
		if m.fileLocked(file) != nil {
			continue
		}
		base := filepath.Base(file)
		e := &pluginEntry{file: file, id: base, name: base, state: stateStarting}
		m.entries = append(m.entries, e)
		todo = append(todo, e)
	}
	m.mu.Unlock()
	m.notifyChange()
	go func() {
		sem := make(chan struct{}, 4)
		var wg sync.WaitGroup
		for _, e := range todo {
			wg.Add(1)
			go func(e *pluginEntry) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				m.startEntry(e)
			}(e)
		}
		wg.Wait()
		if len(todo) > 0 {
			debug.FreeOSMemory()
		}
	}()
}

func (m *Manager) fileLocked(file string) *pluginEntry {
	for _, e := range m.entries {
		if e.file == file {
			return e
		}
	}
	return nil
}

func listXPIs(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := []string{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if !strings.EqualFold(filepath.Ext(e.Name()), ".xpi") {
			continue
		}
		out = append(out, filepath.Join(dir, e.Name()))
	}
	sort.Slice(out, func(i, j int) bool {
		return filepath.Base(out[i]) < filepath.Base(out[j])
	})
	return out
}

func (m *Manager) startEntry(e *pluginEntry) {
	if mi := readManifestInfo(e.file); mi != nil {
		m.mu.Lock()
		e.id = mi.id
		e.name = mi.name
		e.version = mi.version
		e.strictMinVersion = mi.strictMinVersion
		e.strictMaxVersion = mi.strictMaxVersion
		e.description = mi.description
		e.author = mi.author
		e.homepage = mi.homepage
		e.fileSize = mi.fileSize
		m.mu.Unlock()
	}
	m.mu.Lock()
	dup := false
	for _, other := range m.entries {
		if other != e && other.id == e.id {
			dup = true
			break
		}
	}
	enabled := !m.disabled[e.id]
	m.mu.Unlock()
	if dup {
		m.setFailed(e, fmt.Errorf("xpi: 插件 %s 重复", e.id))
		return
	}
	m.notifyChange()

	p, err := m.open(e.file, e.id)
	if err != nil {
		m.setFailed(e, err)
		return
	}
	m.mu.Lock()
	e.plugin = p
	m.mu.Unlock()
	m.snapshot(e)

	if !enabled {
		p.Close()
		m.mu.Lock()
		e.plugin = nil
		m.mu.Unlock()
		m.setState(e, stateOff, "")
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), managerStartTimeout)
	err = p.Startup(ctx)
	cancel()
	if err != nil {
		m.setFailed(e, err)
		return
	}
	m.setState(e, stateRunning, "")
}

type manifestInfo struct {
	id               string
	name             string
	version          string
	strictMinVersion string
	strictMaxVersion string
	description      string
	author           string
	homepage         string
	fileSize         int64
}

func cleanManifestText(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || strings.HasPrefix(s, "__MSG_") {
		return ""
	}
	return s
}

func manifestMeta(mf manifestFile, file string) manifestInfo {
	target := mf.zoteroTarget()
	id := target.ID
	name := cleanManifestText(mf.Name)
	if name == "" {
		name = id
	}
	version := target.Version
	if version == "" {
		version = mf.Version
	}
	author := cleanManifestText(mf.Author)
	if author == "" {
		author = cleanManifestText(mf.Developer.Name)
	}
	homepage := strings.TrimSpace(mf.HomepageURL)
	if homepage == "" {
		homepage = strings.TrimSpace(mf.Developer.URL)
	}
	var size int64
	if st, err := os.Stat(file); err == nil {
		size = st.Size()
	}
	return manifestInfo{
		id:               id,
		name:             name,
		version:          version,
		strictMinVersion: strings.TrimSpace(target.StrictMinVersion),
		strictMaxVersion: strings.TrimSpace(target.StrictMaxVersion),
		description:      cleanManifestText(mf.Description),
		author:           author,
		homepage:         homepage,
		fileSize:         size,
	}
}

func readManifestInfo(file string) *manifestInfo {
	a, err := openArchive(file)
	if err != nil {
		return nil
	}
	mf, err := manifestOf(a)
	if err != nil {
		return nil
	}
	if !validPluginID(mf.zoteroTarget().ID) {
		return nil
	}
	mi := manifestMeta(mf, file)
	return &mi
}

func manifestOf(a *archive) (manifestFile, error) {
	src, ok := a.resolve("manifest.json")
	if !ok {
		return manifestFile{}, errors.New("xpi: 缺少 manifest.json")
	}
	var m manifestFile
	if err := json.Unmarshal([]byte(src), &m); err != nil {
		return manifestFile{}, fmt.Errorf("xpi: 解析 manifest.json 失败：%w", err)
	}
	return m, nil
}

func validPluginID(id string) bool {
	if id == "" {
		return false
	}
	return !strings.ContainsAny(id, "/\\") && !strings.Contains(id, "..")
}

func (m *Manager) Install(ctx context.Context, src string) (PluginInfo, error) {
	a, err := openArchive(src)
	if err != nil {
		return PluginInfo{}, errNotZotero
	}
	mf, err := manifestOf(a)
	if err != nil {
		return PluginInfo{}, errNotZotero
	}
	target := mf.zoteroTarget()
	id := target.ID
	if !validPluginID(id) {
		return PluginInfo{}, errNotZotero
	}
	name := mf.Name
	if name == "" || strings.HasPrefix(name, "__MSG_") {
		name = id
	}
	version := target.Version
	if version == "" {
		version = mf.Version
	}

	m.mu.Lock()
	old := m.findLocked(id)
	m.mu.Unlock()
	if old != nil {
		m.closeEntry(ctx, old)
	}

	file := filepath.Join(m.dir, url.PathEscape(id)+".xpi")
	if err := copyXPIFile(src, file); err != nil {
		return PluginInfo{}, err
	}
	if old != nil && old.file != file {
		os.Remove(old.file)
	}

	mi := manifestMeta(mf, file)
	e := &pluginEntry{
		file:             file,
		fileSize:         mi.fileSize,
		id:               mi.id,
		name:             mi.name,
		version:          mi.version,
		strictMinVersion: mi.strictMinVersion,
		strictMaxVersion: mi.strictMaxVersion,
		description:      mi.description,
		author:           mi.author,
		homepage:         mi.homepage,
		state:            stateStarting,
	}
	m.mu.Lock()
	m.removeLocked(id)
	m.entries = append(m.entries, e)
	m.mu.Unlock()
	m.removeDisabled(id)
	m.notifyChange()

	p, err := m.open(file, id)
	if err != nil {
		m.setFailed(e, err)
		return m.pluginInfo(id), err
	}
	m.mu.Lock()
	e.plugin = p
	m.mu.Unlock()

	sctx, cancel := context.WithTimeout(context.Background(), managerStartTimeout)
	err = p.Startup(sctx)
	cancel()
	if err != nil {
		m.setFailed(e, err)
		return m.pluginInfo(id), nil
	}
	m.setState(e, stateRunning, "")
	return m.pluginInfo(id), nil
}

func (m *Manager) Uninstall(ctx context.Context, id string) error {
	m.mu.Lock()
	e := m.findLocked(id)
	m.mu.Unlock()
	if e != nil {
		m.closeEntry(ctx, e)
	}
	os.Remove(filepath.Join(m.dir, url.PathEscape(id)+".xpi"))
	os.Remove(m.prefsPath(id))
	os.RemoveAll(pluginDataDir(m.prefsPath(id), id))
	m.mu.Lock()
	m.removeLocked(id)
	delete(m.disabled, id)
	m.mu.Unlock()
	m.saveState()
	m.notifyChange()
	return nil
}

func (m *Manager) Discard(file, id string) error {
	m.mu.Lock()
	running := m.fileLocked(file) != nil
	m.mu.Unlock()
	if running {
		return fmt.Errorf("xpi: %s 正在运行", id)
	}
	if err := os.Remove(file); err != nil && !os.IsNotExist(err) {
		return err
	}
	os.Remove(m.prefsPath(id))
	os.RemoveAll(pluginDataDir(m.prefsPath(id), id))
	m.removeDisabled(id)
	return nil
}

func (m *Manager) XPIFiles() []string {
	return listXPIs(m.dir)
}

func (m *Manager) SetEnabled(ctx context.Context, id string, on bool) error {
	m.mu.Lock()
	e := m.findLocked(id)
	m.mu.Unlock()
	if e == nil {
		return fmt.Errorf("xpi: 插件 %s 未安装", id)
	}
	if !on {
		m.closeEntry(ctx, e)
		m.mu.Lock()
		e.plugin = nil
		m.disabled[id] = true
		m.mu.Unlock()
		m.saveState()
		m.setState(e, stateOff, "")
		return nil
	}

	m.mu.Lock()
	running := e.state == stateRunning && e.plugin != nil && !m.disabled[id]
	m.mu.Unlock()
	if running {
		return nil
	}
	m.closeEntry(ctx, e)
	m.mu.Lock()
	e.plugin = nil
	m.mu.Unlock()

	m.removeDisabled(id)
	m.mu.Lock()
	e.state = stateStarting
	e.err = ""
	m.mu.Unlock()
	m.notifyChange()

	p, err := m.open(e.file, id)
	if err != nil {
		m.setFailed(e, err)
		return err
	}
	m.mu.Lock()
	e.plugin = p
	m.mu.Unlock()

	sctx, cancel := context.WithTimeout(context.Background(), managerStartTimeout)
	err = p.Startup(sctx)
	cancel()
	if err != nil {
		m.setFailed(e, err)
		return nil
	}
	m.setState(e, stateRunning, "")
	return nil
}

func (m *Manager) removeDisabled(id string) {
	m.mu.Lock()
	_, had := m.disabled[id]
	delete(m.disabled, id)
	m.mu.Unlock()
	if had {
		m.saveState()
	}
}

func (m *Manager) closeEntry(ctx context.Context, e *pluginEntry) {
	m.mu.Lock()
	p := e.plugin
	running := e.state == stateRunning
	m.mu.Unlock()
	if p == nil {
		return
	}
	if running {
		sctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		_ = p.Shutdown(sctx)
		cancel()
	}
	p.Close()
}

func (m *Manager) Close(ctx context.Context) {
	m.mu.Lock()
	list := append([]*pluginEntry(nil), m.entries...)
	m.mu.Unlock()
	var wg sync.WaitGroup
	for _, e := range list {
		m.mu.Lock()
		p := e.plugin
		running := e.state == stateRunning
		m.mu.Unlock()
		if p == nil {
			continue
		}
		wg.Add(1)
		go func(p *Plugin, running bool) {
			defer wg.Done()
			if running {
				sctx, cancel := context.WithTimeout(ctx, 3*time.Second)
				_ = p.Quit(sctx)
				cancel()
			}
			p.Close()
		}(p, running)
	}
	wg.Wait()
}

func copyXPIFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}
