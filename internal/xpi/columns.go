package xpi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/dop251/goja"
)

const columnBatchSize = 500

var columnListTimeout = 2 * time.Second
var infoRowTimeout = 500 * time.Millisecond
var xpiAwaitTimeout = 10 * time.Second

type ColumnInfo struct {
	PluginID      string
	PluginName    string
	DataKey       string
	Label         string
	Width         int
	FixedWidth    bool
	NoSort        bool
	ZoteroPersist []string
}

type InfoRow struct {
	PluginID  string
	RowID     string
	Label     string
	Value     string
	Multiline bool
	Editable  bool
	Position  string
}

type columnMeta struct {
	ID            string   `json:"id"`
	DataKey       string   `json:"dataKey"`
	Label         string   `json:"label"`
	L10nID        string   `json:"l10nID"`
	PluginID      string   `json:"pluginID"`
	Width         int      `json:"width"`
	FixedWidth    bool     `json:"fixedWidth"`
	NoSort        bool     `json:"noSort"`
	ZoteroPersist []string `json:"zoteroPersist"`
}

type infoRowMeta struct {
	PluginID  string `json:"pluginID"`
	RowID     string `json:"rowID"`
	Label     string `json:"label"`
	L10nID    string `json:"l10nID"`
	Value     string `json:"value"`
	Multiline bool   `json:"multiline"`
	Editable  bool   `json:"editable"`
	Position  string `json:"position"`
}

func (p *Plugin) logError(text string) {
	if text == "" {
		return
	}
	p.mu.Lock()
	p.logs = append(p.logs, "error: "+text)
	p.mu.Unlock()
}

func (p *Plugin) resolveLabel(text, l10nID string) string {
	if l10nID != "" {
		if s, _ := p.l10n(l10nID, nil); s != "" {
			return s
		}
	}
	if text == "" {
		return ""
	}
	s, _ := p.l10n(text, nil)
	return s
}

func (m *Manager) Columns() []ColumnInfo {
	plugins := m.running()
	var out []ColumnInfo
	for _, p := range plugins {
		ctx, cancel := context.WithTimeout(context.Background(), columnListTimeout)
		v, err := p.postValue(ctx, func() (any, error) {
			return p.callXPI("columns")
		})
		cancel()
		if err != nil {
			p.logError("读取插件列失败：" + err.Error())
			continue
		}
		raw, _ := v.(string)
		if raw == "" {
			continue
		}
		var list []columnMeta
		if err := json.Unmarshal([]byte(raw), &list); err != nil {
			p.logError("解析插件列失败：" + err.Error())
			continue
		}
		for _, c := range list {
			info := ColumnInfo{
				PluginID:      c.PluginID,
				PluginName:    p.Name(),
				DataKey:       c.DataKey,
				Label:         p.resolveLabel(c.Label, c.L10nID),
				Width:         c.Width,
				FixedWidth:    c.FixedWidth,
				NoSort:        c.NoSort,
				ZoteroPersist: append([]string(nil), c.ZoteroPersist...),
			}
			if info.PluginID == "" {
				info.PluginID = p.ID()
			}
			if info.ZoteroPersist == nil {
				info.ZoteroPersist = []string{}
			}
			out = append(out, info)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return strings.ToLower(out[i].PluginName) < strings.ToLower(out[j].PluginName)
	})
	return out
}

func (m *Manager) ColumnValues(ctx context.Context, pluginID, dataKey string, ids []int64) (map[int64]string, error) {
	p, ok := m.Plugin(pluginID)
	if !ok || p == nil {
		return nil, fmt.Errorf("xpi: 插件 %s 未运行", pluginID)
	}
	out := make(map[int64]string, len(ids))
	for start := 0; start < len(ids); start += columnBatchSize {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		end := start + columnBatchSize
		if end > len(ids) {
			end = len(ids)
		}
		raw, err := json.Marshal(ids[start:end])
		if err != nil {
			return out, err
		}
		bctx, cancel := context.WithTimeout(ctx, xpiAwaitTimeout)
		v, err := p.awaitXPI(bctx, "columnValues", dataKey, string(raw))
		cancel()
		if err != nil {
			return out, err
		}
		text, _ := v.(string)
		if text == "" {
			continue
		}
		var values map[string]string
		if err := json.Unmarshal([]byte(text), &values); err != nil {
			return out, fmt.Errorf("xpi: 解析列值失败：%w", err)
		}
		for key, value := range values {
			id, err := strconv.ParseInt(key, 10, 64)
			if err != nil {
				continue
			}
			out[id] = value
		}
	}
	return out, nil
}

func (m *Manager) InfoRows(ctx context.Context, itemID int64) []InfoRow {
	var out []InfoRow
	for _, p := range m.running() {
		cctx, cancel := context.WithTimeout(ctx, xpiAwaitTimeout)
		v, err := p.awaitXPI(cctx, "infoRows", itemID)
		cancel()
		if err != nil {
			p.logError("读取信息行失败：" + err.Error())
			continue
		}
		raw, _ := v.(string)
		if raw == "" {
			continue
		}
		var list []infoRowMeta
		if err := json.Unmarshal([]byte(raw), &list); err != nil {
			p.logError("解析信息行失败：" + err.Error())
			continue
		}
		for _, row := range list {
			info := InfoRow{
				PluginID:  row.PluginID,
				RowID:     row.RowID,
				Label:     p.resolveLabel(row.Label, row.L10nID),
				Value:     row.Value,
				Multiline: row.Multiline,
				Editable:  row.Editable,
				Position:  row.Position,
			}
			if info.PluginID == "" {
				info.PluginID = p.ID()
			}
			out = append(out, info)
		}
	}
	return out
}

func (m *Manager) SetInfoRow(ctx context.Context, pluginID, rowID string, itemID int64, value string) error {
	p, ok := m.Plugin(pluginID)
	if !ok || p == nil {
		return fmt.Errorf("xpi: 插件 %s 未运行", pluginID)
	}
	cctx, cancel := context.WithTimeout(ctx, infoRowTimeout)
	defer cancel()
	v, err := p.postValue(cctx, func() (any, error) {
		return p.callXPI("setInfoRow", pluginID, rowID, itemID, value)
	})
	if err != nil {
		return err
	}
	text, _ := v.(string)
	if strings.HasPrefix(text, "error:") {
		return errors.New("xpi: " + strings.TrimSpace(strings.TrimPrefix(text, "error:")))
	}
	return nil
}

func (p *Plugin) awaitXPI(ctx context.Context, method string, args ...any) (any, error) {
	return p.postValue(ctx, func() (any, error) {
		v, err := p.invokeXPI(method, args...)
		if err != nil {
			return nil, err
		}
		if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
			return "", nil
		}
		pr, ok := v.Export().(*goja.Promise)
		if !ok {
			return v.String(), nil
		}
		if err := p.await(ctx, v); err != nil {
			return nil, err
		}
		res := pr.Result()
		if res == nil || goja.IsUndefined(res) || goja.IsNull(res) {
			return "", nil
		}
		return res.String(), nil
	})
}

func (p *Plugin) invokeXPI(method string, args ...any) (goja.Value, error) {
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
	return res, nil
}
