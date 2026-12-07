//go:build mygo_v0_pending

package app

import (
	"context"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/xpi"
)

const (
	xrenderSnapshotTimeout = 3 * time.Second
	xrenderCallTimeout     = 10 * time.Second
)

type xrenderView interface {
	Snapshot(ctx context.Context) (*xpi.ViewNode, error)
	SetValue(ctx context.Context, nodeID int, value string, checked bool) error
	Command(ctx context.Context, nodeID int) error
	OnChange(fn func())
	Close(ctx context.Context) error
}

type pluginViewHost struct {
	a       *App
	repaint func()
	edits   *xrenderEdits

	mu      sync.Mutex
	v       xrenderView
	root    *xpi.ViewNode
	unsup   int
	closed  bool
	dirty   bool
	running bool
}

func newPluginViewHost(a *App, repaint func()) *pluginViewHost {
	h := &pluginViewHost{a: a, repaint: repaint}
	h.edits = newXrenderEdits(h.editValue)
	return h
}

func (h *pluginViewHost) bg(f func()) {
	if h.a == nil {
		go f()
		return
	}
	h.a.bg(f)
}

func (h *pluginViewHost) status(s string) {
	if h.a != nil {
		h.a.setStatus(s)
	}
}

func (h *pluginViewHost) editValue(id int, value string) {
	h.setValue(id, value, false)
}

func (h *pluginViewHost) Attach(v *xpi.View) {
	if v == nil {
		return
	}
	h.attach(v)
}

func (h *pluginViewHost) attach(v xrenderView) {
	if v == nil {
		return
	}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	h.v = v
	h.mu.Unlock()
	v.OnChange(h.changed)
	h.refresh()
}

func (h *pluginViewHost) changed() {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	h.dirty = true
	h.mu.Unlock()
	h.refresh()
}

func (h *pluginViewHost) refresh() {
	h.mu.Lock()
	if h.closed || h.running || h.v == nil {
		h.mu.Unlock()
		return
	}
	h.running = true
	h.dirty = false
	v := h.v
	h.mu.Unlock()
	h.bg(func() { h.snapshot(v) })
}

func (h *pluginViewHost) snapshot(v xrenderView) {
	ctx, cancel := context.WithTimeout(context.Background(), xrenderSnapshotTimeout)
	root, err := v.Snapshot(ctx)
	cancel()
	h.mu.Lock()
	h.running = false
	if err == nil && root != nil && !h.closed {
		h.root = root
		h.unsup = xrenderCountUnsupported(root)
		h.edits.reconcile(root, time.Now())
	}
	again := h.dirty && !h.closed
	h.mu.Unlock()
	if err == nil {
		h.repaintNow()
	}
	if again {
		h.refresh()
	}
}

func (h *pluginViewHost) repaintNow() {
	h.mu.Lock()
	closed := h.closed
	fn := h.repaint
	h.mu.Unlock()
	if closed || fn == nil {
		return
	}
	fn()
}

func (h *pluginViewHost) Root() *xpi.ViewNode {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil
	}
	return h.root
}

func (h *pluginViewHost) Unsupported() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.unsup
}

func (h *pluginViewHost) Close() {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	h.closed = true
	v := h.v
	h.v = nil
	h.root = nil
	h.mu.Unlock()
	if h.edits != nil {
		h.edits.stop()
	}
	if v == nil {
		return
	}
	h.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), xrenderSnapshotTimeout)
		defer cancel()
		v.Close(ctx)
	})
}

func (h *pluginViewHost) current() (xrenderView, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed || h.v == nil {
		return nil, false
	}
	return h.v, true
}

func (h *pluginViewHost) setValue(id int, value string, checked bool) {
	v, ok := h.current()
	if !ok {
		return
	}
	h.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), xrenderCallTimeout)
		defer cancel()
		if err := v.SetValue(ctx, id, value, checked); err != nil {
			h.status("插件设置没改成：" + err.Error())
		}
	})
}

func (h *pluginViewHost) command(id int) {
	v, ok := h.current()
	if !ok {
		return
	}
	h.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), xrenderCallTimeout)
		defer cancel()
		if err := v.Command(ctx, id); err != nil {
			h.status("插件设置没改成：" + err.Error())
		}
	})
}

func (a *App) renderPluginView(c *ui.Context, t *ui.Theme, h *pluginViewHost) {
	if c == nil || t == nil || h == nil {
		return
	}
	root := h.Root()
	if root == nil {
		return
	}
	r := &xrenderer{c: c, t: t, h: h, ed: h.edits}
	ui.Column(c).Gap(8).Children(func() {
		r.node(root)
	})
}
