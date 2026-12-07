//go:build mygo_v0_pending

package app

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/langtr"
)

const (
	trCardW      = 340
	trAutoDelay  = 420 * time.Millisecond
	prefTrAuto   = "langtr.autoSelect"
	prefTrTo     = "langtr.to"
	prefTrSvc    = "langtr.service"
	trDefaultSvc = "edge"
	trDefaultTo  = "zh-CN"
)

type trResult struct {
	Text     string
	Detected string
	Service  string
}

type trFunc func(ctx context.Context, text string, next bool) (trResult, error)

type trSnapshot struct {
	Open     bool
	Loading  bool
	Expanded bool
	Src      string
	Dst      string
	Detected string
	Service  string
	ErrText  string
}

type trCard struct {
	mu       sync.Mutex
	open     bool
	loading  bool
	expanded bool
	src      string
	dst      string
	detected string
	service  string
	errText  string
	seq      int
	offset   ui.Point
	cardH    float32
	cancel   context.CancelFunc
	autoDone string
	selSeen  string
	selAt    time.Time
}

func (k *trCard) height() float32 {
	if k.cardH > 0 {
		return k.cardH
	}
	return 120
}

func (k *trCard) snap() (trSnapshot, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if !k.open {
		return trSnapshot{}, false
	}
	return trSnapshot{
		Open:     k.open,
		Loading:  k.loading,
		Expanded: k.expanded,
		Src:      k.src,
		Dst:      k.dst,
		Detected: k.detected,
		Service:  k.service,
		ErrText:  k.errText,
	}, true
}

func (k *trCard) text() string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.dst
}

func (k *trCard) start(text string, next bool, fn trFunc, wake func()) {
	if fn == nil || strings.TrimSpace(text) == "" {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	k.mu.Lock()
	if k.cancel != nil {
		k.cancel()
	}
	k.seq++
	seq := k.seq
	k.cancel = cancel
	k.autoDone = text
	k.open, k.loading, k.expanded = true, true, false
	k.offset = ui.Point{}
	k.src, k.dst, k.detected, k.service, k.errText = text, "", "", "", ""
	k.mu.Unlock()
	go func() {
		res, err := fn(ctx, text, next)
		k.mu.Lock()
		if seq == k.seq {
			k.loading = false
			if err != nil {
				k.errText = err.Error()
			} else {
				k.dst, k.detected, k.service = res.Text, res.Detected, res.Service
			}
		}
		k.mu.Unlock()
		if wake != nil {
			wake()
		}
	}()
}

func (k *trCard) close() {
	k.mu.Lock()
	if k.cancel != nil {
		k.cancel()
		k.cancel = nil
	}
	k.seq++
	k.open, k.loading = false, false
	k.mu.Unlock()
}

func (k *trCard) toggle() {
	k.mu.Lock()
	k.expanded = !k.expanded
	k.mu.Unlock()
}

func (k *trCard) forget() {
	k.mu.Lock()
	k.autoDone, k.selSeen = "", ""
	k.mu.Unlock()
}

func (k *trCard) auto(c *ui.Context, text string, enabled bool, fn trFunc, wake func()) {
	text = strings.TrimSpace(text)
	if text == "" {
		k.forget()
		return
	}
	if !enabled {
		return
	}
	k.mu.Lock()
	if k.autoDone == text || k.loading {
		k.mu.Unlock()
		return
	}
	if k.selSeen != text {
		k.selSeen = text
		k.selAt = c.Now()
		k.mu.Unlock()
		c.After(trAutoDelay)
		return
	}
	if c.Now().Sub(k.selAt) < trAutoDelay {
		k.mu.Unlock()
		c.After(100 * time.Millisecond)
		return
	}
	k.autoDone = text
	k.mu.Unlock()
	k.start(text, false, fn, wake)
}

type trCardOpts struct {
	Target   string
	CanAnnot bool
	Copy     func(text string)
	Annot    func()
	Redo     func()
	Next     func()
	Close    func()
	Toggle   func()
	Settings func()
	Offset   *ui.Point
	CardH    *float32
	Vocab    func()
	Terms    []termCardMatch
}

func trCardDraw(c *ui.Context, st trSnapshot, x, y, w float32, o trCardOpts) {
	t := c.Theme()
	card := ui.Column(c).Absolute().Left(x).Top(y).Width(w).Padding(10, 10).Gap(6).
		Radius(10).Background(t.Surface).Border(1, t.Border).
		Shadow(0, 8, 22, 0, ui.RGBA(0, 0, 0, 0.18)).Label(tr("翻译卡片"))
	if o.Offset != nil {
		var dragOpts ui.DraggableOptions
		winW, winH := c.Size()
		if winW > 0 && winH > 0 {
			h := float32(120)
			if o.CardH != nil && *o.CardH > 0 {
				h = *o.CardH
			}
			minX := -x
			minY := -y
			maxX := max(minX, winW-w-x)
			maxY := max(minY, winH-h-y)
			dragOpts.Bounds = &ui.Rect{
				X: minX,
				Y: minY,
				W: maxX - minX,
				H: maxY - minY,
			}
			dragOpts.Rigid = true
		}
		card.Draggable(o.Offset, dragOpts)
	}
	if o.CardH != nil {
		card.DrawOver(func(_ *ui.Painter, bounds ui.Rect) {
			*o.CardH = bounds.H
		})
	}
	card.Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			head := tr("翻译")
			if st.Service != "" {
				head = tr(st.Service)
			}
			ui.Text(c, head).FontSize(11).TextColor(t.TextMuted).SingleLine()
			if st.Detected != "" {
				ui.Text(c, tr(langtr.LangName(st.Detected))+" → "+tr(langtr.LangName(o.Target))).
					FontSize(11).TextColor(t.TextMuted).SingleLine()
			}
			ui.Box(c).Grow(1)
			if o.Close != nil {
				if flatIcon(c, "x", tr("收起译文")).Clicked() {
					o.Close()
				}
			}
		})
		switch {
		case st.Loading:
			ui.Text(c, tr("正在翻译…")).FontSize(12.5).TextColor(t.TextMuted)
		case st.ErrText != "":
			ui.Text(c, st.ErrText).FontSize(12.5).TextColor(t.Danger).LineHeight(1.4)
			if o.Redo != nil || o.Settings != nil {
				ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
					if o.Redo != nil {
						if barTextButton(c, tr("重试")).Clicked() {
							o.Redo()
						}
					}
					if o.Settings != nil {
						if barTextButton(c, tr("去设置")).Clicked() {
							o.Settings()
						}
					}
				})
			}
		default:
			ui.Scroll(c).MaxHeight(220).Children(func() {
				if len(o.Terms) > 0 {
					spans := termHighlightSpans(st.Dst, o.Terms, t.Accent.Alpha(0.18), t.Text, 12.5)
					ui.RichText(c, spans...).LineHeight(1.5).Selectable().Label(tr("译文"))
					ui.Row(c).Wrap().Gap(4).Children(func() {
						for _, m := range o.Terms {
							ui.RichText(c,
								ui.Span{Text: tr("术语 "), Size: 10, Color: t.TextMuted},
								ui.Span{Text: m.Src + " → " + m.Dst, Size: 10.5, Background: t.Accent.Alpha(0.16), Radius: 3},
							)
						}
					})
				} else {
					ui.Text(c, st.Dst).FontSize(12.5).LineHeight(1.5).Selectable()
				}
			})
		}
		if !st.Loading && st.ErrText == "" {
			ui.Row(c).Wrap().Gap(2).AlignItems(ui.Center).Children(func() {
				if o.Vocab != nil {
					if barTextButton(c, tr("加入生词本")).Clicked() {
						o.Vocab()
					}
				}
				if o.Copy != nil {
					if barTextButton(c, tr("复制译文")).Clicked() {
						o.Copy(st.Dst)
					}
				}
				if o.Annot != nil && o.CanAnnot {
					if barTextButton(c, tr("存为批注评论")).Clicked() {
						o.Annot()
					}
				}
				if o.Next != nil {
					if barTextButton(c, tr("换一个服务重译")).Clicked() {
						o.Next()
					}
				}
				ui.Box(c).Grow(1)
				label := tr("原文")
				if st.Expanded {
					label = tr("收起原文")
				}
				if barTextButton(c, label).Clicked() {
					if o.Toggle != nil {
						o.Toggle()
					}
				}
			})
		}
		if st.Expanded {
			ui.Text(c, st.Src).FontSize(11.5).TextColor(t.TextMuted).LineHeight(1.45).MaxLines(10)
		}
	})
}
