package app

import (
	"context"
	"math"
	"strings"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/langtr"
)

const (
	trCardW         = 376
	trAutoDelay     = 420 * time.Millisecond
	prefTrAuto      = "langtr.autoSelect"
	prefTrTo        = "langtr.to"
	prefTrSvc       = "langtr.service"
	prefTrFontScale = "langtr.fontScale"
	trDefaultSvc    = "edge"
	trDefaultTo     = "zh-CN"
	trFontMin       = float32(14)
	trFontMax       = float32(26)
	trFontDef       = float32(15)
)

var trFontScaleKeys = []string{"small", "auto", "large", "xlarge"}

var trFontScaleLabels = []string{"偏小", "跟随文献", "偏大", "很大"}

func trFontScaleFactor(pref string) float32 {
	switch strings.TrimSpace(strings.ToLower(pref)) {
	case "small":
		return 0.88
	case "large":
		return 1.15
	case "xlarge":
		return 1.30
	default:
		return 1.0
	}
}

func trScaleFontSize(docSize, scale float32) float32 {
	if docSize <= 0 {
		docSize = trFontDef
	}
	if scale <= 0 {
		scale = 1.0
	}
	v := clampF(docSize*scale, trFontMin, trFontMax)
	return float32(math.Round(float64(v*2))) / 2
}

func trCardWidthFor(fontSize, availW float32) float32 {
	if fontSize <= 0 {
		fontSize = trFontDef
	}
	w := clampF(float32(trCardW)*(fontSize/14.0), float32(trCardW), 560)
	if availW > 0 {
		limit := max(float32(280), availW-24)
		if w > limit {
			w = limit
		}
	}
	return float32(math.Round(float64(w)))
}

func trCardMaxBodyHeight(fontSize, availH float32) float32 {
	if fontSize <= 0 {
		fontSize = trFontDef
	}
	h := clampF(200*(fontSize/14.0), 200, 280)
	if availH > 0 {
		limit := max(float32(160), availH*0.42)
		if h > limit {
			h = limit
		}
	}
	return float32(math.Round(float64(h)))
}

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

type trCardLayout struct {
	FontSize float32
	Width    float32
	MaxBodyH float32
	AutoOn   bool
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

func (k *trCard) isOpen() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.open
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

func (k *trCard) cancelAuto() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.selSeen = ""
	if k.stopAuto != nil {
		k.stopAuto()
		k.stopAuto = nil
	}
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
	if !enabled {
		k.cancelAuto()
		return
	}
	if c == nil {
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
	Target     string
	CanAnnot   bool
	FontSize   float32
	MaxBodyH   float32
	AutoOn     bool
	ToggleAuto func()
	Copy       func(text string)
	Annot      func()
	Redo       func()
	Next       func()
	Close      func()
	Toggle     func()
	Settings   func()
	Offset     *ui.Signal[ui.Point]
	Height     func(h float32)
	Vocab      func()
	Terms      []termCardMatch
}

func trCardMount(k *trCard, at func() (ui.Point, bool), layout func() trCardLayout, opts func(trSnapshot, trCardLayout) trCardOpts) {
	k.bind(ui.Current())
	pos := func() ui.Point {
		k.rev.Get()
		p, _ := at()
		return p
	}
	type trMountKey struct {
		snap trSnapshot
		lay  trCardLayout
	}
	ui.Show(func() bool {
		k.rev.Get()
		_, ok := at()
		_, open := k.snap()
		return open && ok
	}, func() {
		ui.Overlay(func() {
			ui.DynamicOn(func() trMountKey {
				k.rev.Get()
				st, _ := k.snap()
				var lay trCardLayout
				if layout != nil {
					lay = layout()
				}
				return trMountKey{snap: st, lay: lay}
			}, func(mk trMountKey) {
				w := mk.lay.Width
				if w <= 0 {
					w = trCardW
				}
				trCardDraw(mk.snap, pos, w, opts(mk.snap, mk.lay))
			})
		})
	})
}

func trCardDraw(st trSnapshot, at func() ui.Point, w float32, o trCardOpts) {
	c := ui.Current()
	t := ui.Untrack(func() *ui.Theme { return c.Theme() })
	muted := s.TextColor(s.Palette.TextMuted)
	fontSize := o.FontSize
	if fontSize <= 0 {
		fontSize = trFontDef
	}
	maxBodyH := o.MaxBodyH
	if maxBodyH <= 0 {
		maxBodyH = trCardMaxBodyHeight(fontSize, 0)
	}
	metaSize := clampF(fontSize*0.76, 11.5, 14)
	pillSize := clampF(fontSize*0.74, 11, 13.5)
	iconSize := clampF(fontSize*0.84, 13, 16)
	actionSize := clampF(fontSize*0.78, 12, 14)
	srcSize := clampF(fontSize-1.5, 12, 22)
	termLabelSize := clampF(fontSize*0.72, 10.5, 13)
	termChipSize := clampF(fontSize*0.76, 11, 14)
	wrap := ui.Column().Style(
		s.Position(s.Absolute),
		s.Left(func() s.Length { return s.Px(at().X) }),
		s.Top(func() s.Length { return s.Px(at().Y) }),
		s.Width(w),
	)
	wrap.Children(func() {
		card := ui.Column().Style(
			s.Padding(spacePair, spacePair), s.Gap(spaceGroup), s.Radius(10), s.Background(s.Palette.Surface),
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
			ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				head := tr("翻译")
				if st.Service != "" {
					head = tr(st.Service)
				}
				ui.Text(head).Style(s.FontSize(metaSize), muted, s.MaxLines(1), s.Ellipsis("…"), s.Shrink(1))
				if st.Detected != "" {
					ui.Text(tr(langtr.LangName(st.Detected))+" → "+tr(langtr.LangName(o.Target))).
						Style(s.FontSize(metaSize), muted, s.MaxLines(1), s.Ellipsis("…"), s.Shrink(1))
				}
				ui.Spacer()
				if o.ToggleAuto != nil {
					autoFg := s.Palette.TextMuted
					autoBg := hoverFade(s.Background(s.Palette.SurfaceHover))
					var autoBorder s.Attr
					if o.AutoOn {
						autoFg = s.Palette.Accent
						autoBg = s.Background(s.Palette.Accent.Alpha(0.14))
						autoBorder = s.Of(s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(0.3)))
					}
					ui.ButtonBase().Key("tr-card-auto-toggle").
						Label(tr("选中文字后自动翻译")).
						Tooltip(tr("划选文字后自动弹出译文卡片")).
						Style(s.Padding(spaceHair, spaceGroup), s.Radius(5), s.Align(s.Center), s.NoShrink(true), autoBg, autoBorder).
						OnClick(o.ToggleAuto).
						Children(func() {
							ui.Text(tr("自动翻译")).Style(s.FontSize(pillSize), s.TextColor(autoFg), s.SingleLine(true))
						})
				}
				if o.Settings != nil {
					trHeaderIcon("settings", tr("翻译设置"), iconSize).Key("tr-card-settings").OnClick(o.Settings)
				}
				if o.Close != nil {
					trHeaderIcon("x", tr("收起译文"), iconSize).Key("tr-card-close").OnClick(o.Close)
				}
			})
			switch {
			case st.Loading:
				ui.Text(tr("正在翻译…")).Style(s.FontSize(fontSize), muted)
			case st.ErrText != "":
				ui.Text(st.ErrText).Style(s.FontSize(fontSize), s.TextColor(s.Palette.Danger), s.LineHeight(1.45))
				if o.Redo != nil || o.Settings != nil {
					ui.Row().Style(s.Gap(spaceTight), s.Align(s.Center)).Children(func() {
						if o.Redo != nil {
							trActionButton(tr("重试"), actionSize).OnClick(o.Redo)
						}
						if o.Settings != nil {
							trActionButton(tr("去设置"), actionSize).OnClick(o.Settings)
						}
					})
				}
			default:
				ui.ScrollView().Style(s.MaxHeight(maxBodyH)).Children(func() {
					if len(o.Terms) == 0 {
						ui.Text(st.Dst).Selectable().Style(s.FontSize(fontSize), s.LineHeight(1.55))
						return
					}
					ui.Spans(termHighlightSpans(st.Dst, o.Terms, t.Accent.Alpha(0.18), t.Text, fontSize)).
						Selectable().Label(tr("译文")).Style(s.LineHeight(1.55))
					ui.Row().Style(s.Wrap(true), s.Gap(spaceTight)).Children(func() {
						for _, m := range o.Terms {
							ui.RichText(func() {
								ui.Text(tr("术语 ")).Style(s.FontSize(termLabelSize), muted)
								ui.Text(m.Src+" → "+m.Dst).Style(s.FontSize(termChipSize), s.Background(t.Accent.Alpha(0.16)), s.Radius(3))
							})
						}
					})
				})
			}
			if !st.Loading && st.ErrText == "" {
				ui.Row().Style(s.Wrap(true), s.Gap(spaceTight), s.Align(s.Center)).Children(func() {
					if o.Vocab != nil {
						trActionButton(tr("加入生词本"), actionSize).OnClick(o.Vocab)
					}
					if o.Copy != nil {
						trActionButton(tr("复制译文"), actionSize).OnClick(func() { o.Copy(st.Dst) })
					}
					if o.Annot != nil && o.CanAnnot {
						trActionButton(tr("存为批注评论"), actionSize).OnClick(o.Annot)
					}
					if o.Next != nil {
						trActionButton(tr("换一个服务重译"), actionSize).OnClick(o.Next)
					}
					ui.Spacer()
					label := tr("原文")
					if st.Expanded {
						label = tr("收起原文")
					}
					trActionButton(label, actionSize).OnClick(func() {
						if o.Toggle != nil {
							o.Toggle()
						}
					})
				})
			}
			if st.Expanded {
				ui.Text(st.Src).Style(s.FontSize(srcSize), muted, s.LineHeight(1.45), s.MaxLines(10))
			}
		})
	})
}

func trHeaderIcon(icon, label string, size float32) ui.Element {
	return ui.ButtonBase().Style(
		s.Padding(spaceTight), s.Radius(5), s.NoShrink(true),
		hoverFade(s.Background(s.Palette.SurfaceHover)),
	).Label(label).Tooltip(label).Children(func() {
		ui.Icon(icons.Get(icon)).Style(s.FontSize(size), s.TextColor(s.Palette.TextMuted))
	})
}

func trActionButton(label string, size float32) ui.Element {
	return ui.ButtonBase().Style(
		s.Padding(spaceTight, spaceGroup), s.Radius(6),
		hoverFade(s.Background(s.Palette.SurfaceHover)),
	).Label(label).Tooltip(label).Children(func() {
		ui.Text(label).Style(s.FontSize(size), s.TextColor(s.Palette.Text))
	})
}
