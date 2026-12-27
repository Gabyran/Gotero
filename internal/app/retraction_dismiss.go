package app

import (
	"encoding/json"
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
	"gotero/internal/icons"
	"gotero/internal/retraction"
	"gotero/internal/store"
)

const prefRetractionDismissed = "retraction.dismissed"

func retractionDismissToken(d *store.Detail) string {
	if d == nil {
		return ""
	}
	if k := strings.TrimSpace(d.Key); k != "" {
		return k
	}
	if doi := retraction.ExtractDOI(detailFieldsMap(d.Fields)); doi != "" {
		return "doi:" + doi
	}
	if d.ID != 0 {
		return fmt.Sprintf("id:%d", d.ID)
	}
	return ""
}

func (a *App) loadDismissedRetractions() map[string]bool {
	out := map[string]bool{}
	if a == nil || a.st == nil {
		return out
	}
	raw := strings.TrimSpace(a.st.Pref(prefRetractionDismissed, ""))
	if raw == "" {
		return out
	}
	if err := json.Unmarshal([]byte(raw), &out); err == nil {
		return out
	}
	var list []string
	if err := json.Unmarshal([]byte(raw), &list); err == nil {
		for _, k := range list {
			if k = strings.TrimSpace(k); k != "" {
				out[k] = true
			}
		}
	}
	return out
}

func (a *App) isRetractionDismissed(d *store.Detail) bool {
	tok := retractionDismissToken(d)
	if tok == "" {
		return false
	}
	return a.loadDismissedRetractions()[tok]
}

func (a *App) dismissRetraction(d *store.Detail) {
	if a == nil || a.st == nil {
		return
	}
	tok := retractionDismissToken(d)
	if tok == "" {
		return
	}
	m := a.loadDismissedRetractions()
	m[tok] = true
	raw, err := json.Marshal(m)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	if err := a.st.SetPref(prefRetractionDismissed, string(raw)); err != nil {
		a.setStatus(err.Error())
		return
	}
	bumpRev(a.retractionRevSig())
}

func (a *App) retractionBannerWithDismiss(curD func() *store.Detail) {
	rev := a.retractionRevSig()
	langRev := a.sig().langRev

	lookup := func() (*store.Detail, retraction.Record, bool) {
		rev.Get()
		d := curD()
		if d == nil || a.isRetractionDismissed(d) {
			return nil, retraction.Record{}, false
		}
		idx := a.retractionIndex()
		if idx == nil {
			return nil, retraction.Record{}, false
		}
		rec, ok := idx.LookupFields(detailFieldsMap(d.Fields))
		if !ok {
			return nil, retraction.Record{}, false
		}
		return d, rec, true
	}

	ui.Show(func() bool {
		_, _, ok := lookup()
		return ok
	}, func() {
		ui.Row().Style(
			s.NoShrink(true),
			s.Margin(spaceGroup, spaceInset, 0, spaceInset),
			s.Padding(spacePair, spacePair),
			s.Gap(spaceGroup),
			s.Align(s.Start),
			s.Radius(8),
			s.Background(marginStyle.MarkSoft),
			s.BorderWidth(1),
			s.BorderColor(marginStyle.Mark),
		).Children(func() {
			ui.Icon(icons.Get("circle-alert")).Style(
				s.FontSize(15),
				s.TextColor(marginStyle.Mark),
				s.NoShrink(true),
				s.Margin(0, 0, 0, 0),
			)
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(spaceTight)).Children(func() {
				ui.Text(func() string {
					langRev.Get()
					_, rec, ok := lookup()
					if !ok {
						return ""
					}
					return retractionHeadline(rec.RetractionNature, i18n.Current() == i18n.EnUS)
				}).Style(
					s.FontSize(12.5),
					s.FontWeight(600),
					s.LineHeight(1.35),
					s.TextColor(marginStyle.Mark),
				)
				ui.Show(func() bool {
					langRev.Get()
					_, rec, ok := lookup()
					return ok && retractionMetaLine(rec, i18n.Current() == i18n.EnUS) != ""
				}, func() {
					ui.Text(func() string {
						langRev.Get()
						_, rec, ok := lookup()
						if !ok {
							return ""
						}
						return retractionMetaLine(rec, i18n.Current() == i18n.EnUS)
					}).Style(
						s.FontSize(11.5),
						s.LineHeight(1.4),
						s.TextColor(marginStyle.Ink),
					)
				})
			})
			ui.ButtonBase().Key("retraction-dismiss").
				Style(
					s.NoShrink(true),
					s.Padding(spaceTight, spaceGroup),
					s.Radius(6),
					s.BorderWidth(1),
					s.BorderColor(marginStyle.Mark),
					s.TextColor(marginStyle.Mark),
					hoverFade(s.Background(s.Palette.SurfaceHover)),
				).
				OnClick(func() {
					d, _, ok := lookup()
					if !ok {
						return
					}
					a.dismissRetraction(d)
				}).
				Children(func() {
					ui.Text(func() string {
						langRev.Get()
						return tr("隐藏此提示")
					}).Style(
						s.FontSize(11),
						s.FontWeight(500),
						s.TextColor(marginStyle.Mark),
						s.SingleLine(true),
					)
				})
		})
	})
}
