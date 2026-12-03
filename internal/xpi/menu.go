package xpi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var menuQueryTimeout = time.Second

type MenuNode struct {
	ID       string
	Type     string
	Label    string
	Icon     string
	Disabled bool
	Hidden   bool
	Checked  bool
	Children []MenuNode
}

type PluginMenu struct {
	PluginID   string
	PluginName string
	Nodes      []MenuNode
}

type menuJSON struct {
	ID       string     `json:"id"`
	Type     string     `json:"type"`
	Label    string     `json:"label"`
	Icon     string     `json:"icon"`
	Disabled bool       `json:"disabled"`
	Hidden   bool       `json:"hidden"`
	Checked  bool       `json:"checked"`
	Children []menuJSON `json:"children"`
}

func (m *Manager) Menus(ctx context.Context, target string, sel Selection) []PluginMenu {
	if strings.TrimSpace(target) == "" {
		return nil
	}
	out := []PluginMenu{}
	for _, p := range m.running() {
		if ctx.Err() != nil {
			return out
		}
		menu := m.pluginMenu(ctx, p, target, sel)
		if len(menu.Nodes) == 0 {
			continue
		}
		out = append(out, menu)
	}
	return out
}

func (m *Manager) pluginMenu(ctx context.Context, p *Plugin, target string, sel Selection) PluginMenu {
	menu := PluginMenu{PluginID: p.ID(), PluginName: p.Name()}
	qctx, cancel := context.WithTimeout(ctx, menuQueryTimeout)
	defer cancel()
	raw, err := p.menuCall(qctx, sel, "menus", target)
	if err != nil {
		return menu
	}
	nodes, err := decodeMenuNodes(raw)
	if err != nil {
		return menu
	}
	menu.Nodes = cleanMenuNodes(nodes)
	return menu
}

func (m *Manager) InvokeMenu(ctx context.Context, pluginID, nodeID string, sel Selection) error {
	if pluginID == "" || nodeID == "" {
		return errors.New("xpi: 菜单参数为空")
	}
	p, ok := m.Plugin(pluginID)
	if !ok {
		return fmt.Errorf("xpi: 插件 %s 不在运行", pluginID)
	}
	qctx, cancel := context.WithTimeout(ctx, menuQueryTimeout)
	defer cancel()
	_, err := p.menuCall(qctx, sel, "invokeMenu", nodeID)
	return err
}

func (p *Plugin) menuCall(ctx context.Context, sel Selection, method string, args ...any) (any, error) {
	payload, err := json.Marshal(sel)
	if err != nil {
		return nil, err
	}
	return p.postValue(ctx, func() (any, error) {
		if _, err := p.callXPI("setSelection", string(payload)); err != nil {
			return nil, err
		}
		return p.callXPI(method, args...)
	})
}

func decodeMenuNodes(raw any) ([]MenuNode, error) {
	text, ok := raw.(string)
	if !ok {
		return nil, errors.New("xpi: 菜单结果不是字符串")
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, nil
	}
	var list []menuJSON
	if err := json.Unmarshal([]byte(text), &list); err != nil {
		return nil, fmt.Errorf("xpi: 解析菜单失败：%w", err)
	}
	out := make([]MenuNode, 0, len(list))
	for _, n := range list {
		out = append(out, n.menuNode())
	}
	return out, nil
}

func (n menuJSON) menuNode() MenuNode {
	node := MenuNode{
		ID:       n.ID,
		Type:     n.Type,
		Label:    n.Label,
		Icon:     n.Icon,
		Disabled: n.Disabled,
		Hidden:   n.Hidden,
		Checked:  n.Checked,
	}
	if node.Type == "" {
		node.Type = "item"
	}
	if len(n.Children) > 0 {
		node.Children = make([]MenuNode, 0, len(n.Children))
		for _, c := range n.Children {
			node.Children = append(node.Children, c.menuNode())
		}
	}
	return node
}

func cleanMenuNodes(nodes []MenuNode) []MenuNode {
	out := make([]MenuNode, 0, len(nodes))
	for _, n := range nodes {
		if n.Hidden {
			continue
		}
		switch n.Type {
		case "separator":
			out = append(out, MenuNode{ID: n.ID, Type: "separator"})
		case "submenu":
			children := cleanMenuNodes(n.Children)
			if len(children) == 0 {
				continue
			}
			n.Children = children
			out = append(out, n)
		default:
			n.Children = nil
			out = append(out, n)
		}
	}
	return trimSeparators(out)
}

func trimSeparators(nodes []MenuNode) []MenuNode {
	out := make([]MenuNode, 0, len(nodes))
	for _, n := range nodes {
		if n.Type == "separator" {
			if len(out) == 0 || out[len(out)-1].Type == "separator" {
				continue
			}
		}
		out = append(out, n)
	}
	for len(out) > 0 && out[len(out)-1].Type == "separator" {
		out = out[:len(out)-1]
	}
	return out
}
