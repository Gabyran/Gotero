package xpi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
)

type ViewNode struct {
	ID       int               `json:"ID"`
	Tag      string            `json:"Tag"`
	Attrs    map[string]string `json:"Attrs"`
	Text     string            `json:"Text"`
	Value    string            `json:"Value"`
	Checked  bool              `json:"Checked"`
	Disabled bool              `json:"Disabled"`
	Hidden   bool              `json:"Hidden"`
	Children []ViewNode        `json:"Children"`
}

type PrefPaneInfo struct {
	ID         string `json:"ID"`
	Label      string `json:"Label"`
	PluginID   string `json:"PluginID"`
	PluginName string `json:"PluginName"`
	Icon       string `json:"Icon"`
	Src        string `json:"Src"`
}

type SectionInfo struct {
	PluginID string `json:"PluginID"`
	PaneID   string `json:"PaneID"`
	Label    string `json:"Label"`
	Icon     string `json:"Icon"`
	Summary  string `json:"Summary"`
}

type View struct {
	m    *Manager
	p    *Plugin
	id   string
	kind string

	mu       sync.Mutex
	onChange func()
	timer    *time.Timer
	closed   bool
}

const viewCallTimeout = 5 * time.Second

const viewChangeDelay = 300 * time.Millisecond

var (
	viewMu sync.Mutex
	views  = map[string]*View{}
)

func addView(v *View) {
	viewMu.Lock()
	views[v.id] = v
	viewMu.Unlock()
}

func dropView(id string) {
	viewMu.Lock()
	delete(views, id)
	viewMu.Unlock()
}

func touchView(id string) {
	viewMu.Lock()
	v := views[id]
	viewMu.Unlock()
	if v != nil {
		v.touch()
	}
}

func (v *View) touch() {
	v.mu.Lock()
	if v.closed {
		v.mu.Unlock()
		return
	}
	if v.timer == nil {
		v.timer = time.AfterFunc(viewChangeDelay, v.fire)
	}
	v.mu.Unlock()
}

func (v *View) fire() {
	v.mu.Lock()
	v.timer = nil
	closed := v.closed
	fn := v.onChange
	v.mu.Unlock()
	if closed || fn == nil {
		return
	}
	fn()
}

func (v *View) call(ctx context.Context, method string, args ...any) (string, error) {
	if v == nil || v.p == nil {
		return "", errors.New("xpi: 视图不可用")
	}
	p := v.p
	all := make([]any, 0, len(args)+1)
	all = append(all, v.id)
	all = append(all, args...)
	v.mu.Lock()
	closed := v.closed
	v.mu.Unlock()
	if closed {
		return "", errors.New("xpi: 视图已关闭")
	}
	val, err := p.postValue(ctx, func() (any, error) {
		return p.callXPI(method, all...)
	})
	if err != nil {
		return "", err
	}
	s, _ := val.(string)
	return s, nil
}

func (v *View) Snapshot(ctx context.Context) (*ViewNode, error) {
	raw, err := v.call(ctx, "viewSnapshot")
	if err != nil {
		return nil, err
	}
	var node ViewNode
	if err := json.Unmarshal([]byte(raw), &node); err != nil {
		return nil, fmt.Errorf("xpi: 解析节点快照失败：%w", err)
	}
	return &node, nil
}

func (v *View) SetValue(ctx context.Context, nodeID int, value string, checked bool) error {
	_, err := v.call(ctx, "viewSetValue", nodeID, value, checked)
	return err
}

func (v *View) Command(ctx context.Context, nodeID int) error {
	_, err := v.call(ctx, "viewCommand", nodeID)
	return err
}

func (v *View) SetItem(ctx context.Context, itemID int64) error {
	_, err := v.call(ctx, "viewSetItem", itemID)
	return err
}

func (v *View) OnChange(fn func()) {
	v.mu.Lock()
	v.onChange = fn
	v.mu.Unlock()
}

func (v *View) Close(ctx context.Context) error {
	v.mu.Lock()
	if v.closed {
		v.mu.Unlock()
		return nil
	}
	v.mu.Unlock()
	_, err := v.call(ctx, "viewClose")
	v.mu.Lock()
	v.closed = true
	if v.timer != nil {
		v.timer.Stop()
		v.timer = nil
	}
	v.mu.Unlock()
	dropView(v.id)
	return err
}

func (m *Manager) PrefPanes(pluginID string) []PrefPaneInfo {
	out := []PrefPaneInfo{}
	for _, p := range m.running() {
		if pluginID != "" && p.ID() != pluginID {
			continue
		}
		list, err := runningPanes(p)
		if err != nil {
			continue
		}
		out = append(out, list...)
	}
	return out
}

func (m *Manager) Sections() []SectionInfo {
	out := []SectionInfo{}
	for _, p := range m.running() {
		list, err := runningSections(p)
		if err != nil {
			continue
		}
		out = append(out, list...)
	}
	return out
}

func (m *Manager) OpenPane(ctx context.Context, pluginID, paneID string) (*View, error) {
	p := m.pluginForPane(pluginID, paneID)
	if p == nil {
		return nil, fmt.Errorf("xpi: 找不到设置页 %s", paneID)
	}
	raw, err := p.postValueString(ctx, "openPane", pluginID, paneID)
	if err != nil {
		return nil, err
	}
	id, err := viewIDOf(raw)
	if err != nil {
		return nil, err
	}
	v := &View{m: m, p: p, id: id, kind: "pane"}
	addView(v)
	return v, nil
}

func (m *Manager) OpenSection(ctx context.Context, pluginID, paneID string, itemID int64) (*View, error) {
	p := m.pluginForSection(pluginID, paneID)
	if p == nil {
		return nil, fmt.Errorf("xpi: 找不到条目面板 %s", paneID)
	}
	raw, err := p.postValueString(ctx, "openSection", pluginID, paneID, itemID)
	if err != nil {
		return nil, err
	}
	id, err := viewIDOf(raw)
	if err != nil {
		return nil, err
	}
	v := &View{m: m, p: p, id: id, kind: "section"}
	addView(v)
	return v, nil
}

func viewIDOf(raw string) (string, error) {
	var res struct {
		ID    string `json:"id"`
		Error string `json:"error"`
	}
	if raw == "" {
		return "", errors.New("xpi: 视图未返回标识")
	}
	if err := json.Unmarshal([]byte(raw), &res); err != nil {
		return "", fmt.Errorf("xpi: 解析视图标识失败：%w", err)
	}
	if res.Error != "" {
		return "", errors.New(res.Error)
	}
	if res.ID == "" {
		return "", errors.New("xpi: 视图未返回标识")
	}
	return res.ID, nil
}

func (p *Plugin) postValueString(ctx context.Context, method string, args ...any) (string, error) {
	val, err := p.postValue(ctx, func() (any, error) {
		return p.callXPI(method, args...)
	})
	if err != nil {
		return "", err
	}
	s, _ := val.(string)
	return s, nil
}

func runningPanes(p *Plugin) ([]PrefPaneInfo, error) {
	ctx, cancel := context.WithTimeout(context.Background(), viewCallTimeout)
	defer cancel()
	raw, err := p.postValueString(ctx, "panes")
	if err != nil {
		return nil, err
	}
	var out []PrefPaneInfo
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, err
	}
	return out, nil
}

func runningSections(p *Plugin) ([]SectionInfo, error) {
	ctx, cancel := context.WithTimeout(context.Background(), viewCallTimeout)
	defer cancel()
	raw, err := p.postValueString(ctx, "sections")
	if err != nil {
		return nil, err
	}
	var out []SectionInfo
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (m *Manager) pluginForPane(pluginID, paneID string) *Plugin {
	if pluginID != "" {
		if p, ok := m.Plugin(pluginID); ok {
			return p
		}
	}
	for _, p := range m.running() {
		list, err := runningPanes(p)
		if err != nil {
			continue
		}
		for _, pane := range list {
			if pluginID != "" && pane.PluginID != pluginID {
				continue
			}
			if pane.ID == paneID {
				return p
			}
		}
	}
	return nil
}

func (m *Manager) pluginForSection(pluginID, paneID string) *Plugin {
	if pluginID != "" {
		if p, ok := m.Plugin(pluginID); ok {
			return p
		}
	}
	for _, p := range m.running() {
		list, err := runningSections(p)
		if err != nil {
			continue
		}
		for _, sec := range list {
			if pluginID != "" && sec.PluginID != pluginID {
				continue
			}
			if sec.PaneID == paneID {
				return p
			}
		}
	}
	return nil
}
