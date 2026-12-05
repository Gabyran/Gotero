package xpi

import (
	"encoding/json"
	"fmt"

	"github.com/dop251/goja"
)

type Library interface {
	Item(id int64) (*ItemData, bool)
	ItemIDs() []int64
	SaveItem(*ItemData) error
}

type ItemData struct {
	ID        int64             `json:"ID"`
	Key       string            `json:"Key"`
	LibraryID int               `json:"LibraryID"`
	ItemType  string            `json:"ItemType"`
	Fields    map[string]string `json:"Fields"`
	Tags      []string          `json:"Tags"`
	Deleted   bool              `json:"Deleted"`

	TagsAdded   []string `json:"TagsAdded"`
	TagsRemoved []string `json:"TagsRemoved"`
}

type Registrations struct {
	PrefPanes         int
	Columns           int
	Sections          int
	Menus             int
	NotifierObservers int
	ReaderListeners   int
}

func itemToMap(d *ItemData) map[string]any {
	fields := d.Fields
	if fields == nil {
		fields = map[string]string{}
	}
	tags := d.Tags
	if tags == nil {
		tags = []string{}
	}
	return map[string]any{
		"ID":        d.ID,
		"Key":       d.Key,
		"LibraryID": d.LibraryID,
		"ItemType":  d.ItemType,
		"Fields":    fields,
		"Tags":      tags,
		"Deleted":   d.Deleted,
	}
}

var hostModules []func(p *Plugin, h *goja.Object)

func registerHostModule(fn func(p *Plugin, h *goja.Object)) {
	hostModules = append(hostModules, fn)
}

func (p *Plugin) installHost() {
	rt := p.rt
	h := rt.NewObject()

	h.Set("info", func() map[string]any {
		return map[string]any{"id": p.id, "version": p.version, "rootURI": p.rootURI}
	})

	h.Set("log", func(level string, msg string) {
		p.mu.Lock()
		p.logs = append(p.logs, level+": "+msg)
		p.mu.Unlock()
	})

	h.Set("missing", func(name string) {
		p.mu.Lock()
		p.missing[name] = true
		p.mu.Unlock()
	})

	h.Set("uiReady", func() {
		if p.inStartup {
			p.uiReadySeen = true
		}
	})

	h.Set("reg", func(kind string, delta int) {
		p.mu.Lock()
		defer p.mu.Unlock()
		var target *int
		switch kind {
		case "pane":
			target = &p.reg.PrefPanes
		case "column":
			target = &p.reg.Columns
		case "section":
			target = &p.reg.Sections
		case "menu":
			target = &p.reg.Menus
		case "notifier":
			target = &p.reg.NotifierObservers
		case "reader":
			target = &p.reg.ReaderListeners
		default:
			return
		}
		*target += delta
		if *target < 0 {
			*target = 0
		}
	})

	h.Set("prefGet", func(key string) goja.Value {
		v, ok := p.prefs.get(key)
		if !ok {
			return goja.Undefined()
		}
		return rt.ToValue(v)
	})

	h.Set("prefSet", func(key string, value goja.Value) error {
		if value == nil || goja.IsUndefined(value) {
			return p.prefs.set(key, nil)
		}
		return p.prefs.set(key, value.Export())
	})

	h.Set("prefClear", func(key string) error {
		return p.prefs.clear(key)
	})

	h.Set("registerChrome", func(kind, pkg, base string) {
		p.arch.registerChrome(kind, pkg, base)
	})

	h.Set("readFile", func(ref string) (string, error) {
		return p.arch.read(ref)
	})

	h.Set("runScript", func(ref string) string {
		src, err := p.arch.read(ref)
		if err != nil {
			return err.Error()
		}
		prg, err := goja.CompileCompact(ref, src, false)
		if err != nil {
			return err.Error()
		}
		if _, err := p.rt.RunProgram(prg); err != nil {
			return jsError(err).Error()
		}
		return ""
	})

	h.Set("item", func(id int64) map[string]any {
		d, ok := p.lib.Item(id)
		if !ok || d == nil {
			return nil
		}
		return itemToMap(d)
	})

	h.Set("itemIDs", func() []int64 {
		return p.lib.ItemIDs()
	})

	h.Set("saveItem", func(raw string) error {
		var d ItemData
		if err := json.Unmarshal([]byte(raw), &d); err != nil {
			return fmt.Errorf("xpi: 解析条目失败：%w", err)
		}
		return p.lib.SaveItem(&d)
	})

	h.Set("setTimeout", func(call goja.FunctionCall) goja.Value {
		fn, ok := goja.AssertFunction(call.Argument(0))
		if !ok {
			return goja.Undefined()
		}
		ms := call.Argument(1).ToFloat()
		var args []goja.Value
		if len(call.Arguments) > 2 {
			if arr := call.Argument(2).ToObject(rt); arr != nil {
				n := int(arr.Get("length").ToInteger())
				for i := 0; i < n; i++ {
					args = append(args, arr.Get(fmt.Sprint(i)))
				}
			}
		}
		return rt.ToValue(p.addTimer(fn, ms, args))
	})

	h.Set("clearTimeout", func(id int64) {
		p.removeTimer(id)
	})

	for _, install := range hostModules {
		install(p, h)
	}

	rt.Set("__host", h)
}
