package app

import (
	"context"
	"strings"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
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
	cardH    float32
	cancel   context.CancelFunc
	autoDone string
	selSeen  string
	stopAuto func()

	once   sync.Once
	rev    *ui.Signal[int]
	offset *ui.Signal[ui.Point]
	ctx    *ui.Context
}

func (k *trCard) signals() {
	k.once.Do(func() {
		k.rev = ui.NewSignal(0)
		k.offset = ui.NewSignal(ui.Point{})
	})
}

func (k *trCard) bind(c *ui.Context) {
	k.signals()
	k.mu.Lock()
	k.ctx = c
	k.mu.Unlock()
}

func (k *trCard) context() *ui.Context {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.ctx
}

func (k *trCard) bump() {
	k.signals()
	bumpRev(k.rev)
}

func (k *trCard) height() float32 {
	if k.cardH > 0 {
		return k.cardH
	}
	return 120
}

func (k *trCard) setHeight(h float32) {
	if absF(h-k.cardH) <= 0.5 {
		return
	}
	k.cardH = h
	if c := k.context(); c != nil {
		c.Post(k.bump)
	}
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
	k.signals()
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
	k.src, k.dst, k.detected, k.service, k.errText = text, "", "", "", ""
	k.mu.Unlock()
	k.offset.Set(ui.Point{})
	k.bump()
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
		c := k.ctx
		k.mu.Unlock()
		if c != nil {
			c.Post(k.bump)
		}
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
	k.bump()
}

func (k *trCard) toggle() {
	k.mu.Lock()
	k.expanded = !k.expanded
	k.mu.Unlock()
	k.bump()
}

func (k *trCard) forget() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.autoDone, k.selSeen = "", ""
	if k.stopAuto != nil {
		k.stopAuto()
		k.stopAuto = nil
	}
}

func (k *trCard) auto(c *ui.Context, text string, enabled bool, fn trFunc, wake func()) {
	text = strings.TrimSpace(text)
	if text == "" {
		k.forget()
		return
	}
	if !enabled || c == nil {
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.autoDone == text || k.selSeen == text {
		return
	}
	k.selSeen = text
	if k.stopAuto != nil {
		k.stopAuto()
	}
	k.stopAuto = c.After(trAutoDelay, func() {
		k.mu.Lock()
		due := k.selSeen == text && k.autoDone != text
		k.mu.Unlock()
		if due {
			k.start(text, false, fn, wake)
		}
	})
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
	Offset   *ui.Signal[ui.Point]
	Height   func(h float32)
	Vocab    func()
	Terms    []termCardMatch
}

func trCardMount(k *trCard, at func() (ui.Point, bool), opts func(trSnapshot) trCardOpts) {
	k.bind(ui.Current())
	pos := func() ui.Point {
		k.rev.Get()
		p, _ := at()
		return p
	}
	ui.Show(func() bool {
		k.rev.Get()
		_, ok := at()
		_, open := k.snap()
		return open && ok
	}, func() {
		ui.Overlay(func() {
			ui.DynamicOn(func() trSnapshot {
				k.rev.Get()
				st, _ := k.snap()
				return st
			}, func(st trSnapshot) {
				trCardDraw(st, pos, trCardW, opts(st))
			})
		})
	})
}

func trCardDraw(st trSnapshot, at func() ui.Point, w float32, o trCardOpts) {
	c := ui.Current()
	t := ui.Untrack(func() *ui.Theme { return c.Theme() })
	muted := s.TextColor(s.Palette.TextMuted)
	wrap := ui.Column().Style(
		s.Position(s.Absolute),
		s.Left(func() s.Length { return s.Px(at().X) }),
		s.Top(func() s.Length { return s.Px(at().Y) }),
		s.Width(w),
	)
	wrap.Children(func() {
		card := ui.Column().Style(
			s.Padding(10), s.Gap(6), s.Radius(10), s.Background(s.Palette.Surface),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Shadow(s.BoxShadow{Y: 8, Blur: 22, Color: s.RGBA(0, 0, 0, 0.18)}),
		).Label(tr("翻译卡片"))
		limit := &ui.Rect{X: -1e5, Y: -1e5, W: 2e5, H: 2e5}
		if o.Offset != nil {
			card.Draggable(o.Offset, ui.DraggableOptions{Bounds: limit, Rigid: true})
		}
		card.DrawOver(func(_ *ui.Painter, b ui.Rect) {
			base, win := wrap.Bounds(), c.Root().Bounds()
			if win.W > 0 && win.H > 0 {
				*limit = ui.Rect{X: -base.X, Y: -base.Y, W: max(0, win.W-w), H: max(0, win.H-b.H)}
			}
			if o.Height != nil {
				o.Height(b.H)
			}
		})
		card.Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				head := tr("翻译")
				if st.Service != "" {
					head = tr(st.Service)
				}
				ui.Text(head).Style(s.FontSize(11), muted, s.MaxLines(1))
				if st.Detected != "" {
					ui.Text(tr(langtr.LangName(st.Detected))+" → "+tr(langtr.LangName(o.Target))).
						Style(s.FontSize(11), muted, s.MaxLines(1))
				}
				ui.Spacer()
				if o.Close != nil {
					flowFlatIcon("x", tr("收起译文")).OnClick(o.Close)
				}
			})
			switch {
			case st.Loading:
				ui.Text(tr("正在翻译…")).Style(s.FontSize(12.5), muted)
			case st.ErrText != "":
				ui.Text(st.ErrText).Style(s.FontSize(12.5), s.TextColor(s.Palette.Danger), s.LineHeight(1.4))
				if o.Redo != nil || o.Settings != nil {
					ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
						if o.Redo != nil {
							barTextButton(tr("重试")).OnClick(o.Redo)
						}
						if o.Settings != nil {
							barTextButton(tr("去设置")).OnClick(o.Settings)
						}
					})
				}
			default:
				ui.ScrollView().Style(s.MaxHeight(220)).Children(func() {
					if len(o.Terms) == 0 {
						ui.Text(st.Dst).Selectable().Style(s.FontSize(12.5), s.LineHeight(1.5))
						return
					}
					ui.Spans(termHighlightSpans(st.Dst, o.Terms, t.Accent.Alpha(0.18), t.Text, 12.5)).
						Selectable().Label(tr("译文")).Style(s.LineHeight(1.5))
					ui.Row().Style(s.Wrap(true), s.Gap(4)).Children(func() {
						for _, m := range o.Terms {
							ui.RichText(func() {
								ui.Text(tr("术语 ")).Style(s.FontSize(10), muted)
								ui.Text(m.Src+" → "+m.Dst).Style(s.FontSize(10.5), s.Background(t.Accent.Alpha(0.16)), s.Radius(3))
							})
						}
					})
				})
			}
			if !st.Loading && st.ErrText == "" {
				ui.Row().Style(s.Wrap(true), s.Gap(2), s.Align(s.Center)).Children(func() {
					if o.Vocab != nil {
						barTextButton(tr("加入生词本")).OnClick(o.Vocab)
					}
					if o.Copy != nil {
						barTextButton(tr("复制译文")).OnClick(func() { o.Copy(st.Dst) })
					}
					if o.Annot != nil && o.CanAnnot {
						barTextButton(tr("存为批注评论")).OnClick(o.Annot)
					}
					if o.Next != nil {
						barTextButton(tr("换一个服务重译")).OnClick(o.Next)
					}
					ui.Spacer()
					label := tr("原文")
					if st.Expanded {
						label = tr("收起原文")
					}
					barTextButton(label).OnClick(func() {
						if o.Toggle != nil {
							o.Toggle()
						}
					})
				})
			}
			if st.Expanded {
				ui.Text(st.Src).Style(s.FontSize(11.5), muted, s.LineHeight(1.45), s.MaxLines(10))
			}
		})
	})
}
