package app

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
	"gotero/internal/icons"
	"gotero/internal/preprint"
	"gotero/internal/store"
	"gotero/internal/zschema"
)

type preprintHit struct {
	ref   preprint.PreprintRef
	pub   preprint.PublishedVersion
	found bool
}

type preprintAppState struct {
	mu       sync.RWMutex
	checker  *preprint.Checker
	results  map[string]preprintHit
	inflight map[string]bool
	upgraded map[string]bool
	rev      *ui.Signal[int]
}

var (
	preprintMu  sync.Mutex
	preprintMap = map[*App]*preprintAppState{}
)

func preprintStateOf(a *App) *preprintAppState {
	preprintMu.Lock()
	defer preprintMu.Unlock()
	st := preprintMap[a]
	if st == nil {
		st = &preprintAppState{
			results:  map[string]preprintHit{},
			inflight: map[string]bool{},
			upgraded: map[string]bool{},
			rev:      ui.NewSignal(0),
		}
		preprintMap[a] = st
	}
	return st
}

func (a *App) preprintRevSig() *ui.Signal[int] {
	return preprintStateOf(a).rev
}

func (a *App) setPreprintChecker(c *preprint.Checker) {
	st := preprintStateOf(a)
	st.mu.Lock()
	st.checker = c
	st.mu.Unlock()
}

func (a *App) preprintChecker() *preprint.Checker {
	st := preprintStateOf(a)
	st.mu.Lock()
	c := st.checker
	if c == nil {
		c = preprint.NewChecker()
		st.checker = c
	}
	st.mu.Unlock()
	return c
}

func preprintItemKey(d *store.Detail) string {
	if d == nil {
		return ""
	}
	if d.Key != "" {
		return d.Key
	}
	return strconv.FormatInt(d.ID, 10)
}

func preprintCacheKey(d *store.Detail, ref preprint.PreprintRef) string {
	return preprintItemKey(d) + "|" + strings.ToLower(ref.LookupDOI())
}

func (a *App) maybeCheckPreprint(d *store.Detail) {
	if a == nil || d == nil || d.Deleted {
		return
	}
	ref, ok := preprint.DetectPreprint(d.Type, detailFieldsMap(d.Fields))
	if !ok || ref.LookupDOI() == "" {
		return
	}
	itemKey := preprintItemKey(d)
	cacheKey := preprintCacheKey(d, ref)
	st := preprintStateOf(a)

	st.mu.Lock()
	if testing.Testing() && st.checker == nil {
		st.mu.Unlock()
		return
	}
	if st.upgraded[itemKey] || st.inflight[cacheKey] {
		st.mu.Unlock()
		return
	}
	if _, done := st.results[cacheKey]; done {
		st.mu.Unlock()
		return
	}
	st.inflight[cacheKey] = true
	st.mu.Unlock()

	checker := a.preprintChecker()
	a.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		pub, found, err := checker.Check(ctx, ref)
		a.onUI(func() {
			st.mu.Lock()
			delete(st.inflight, cacheKey)
			if err == nil {
				st.results[cacheKey] = preprintHit{ref: ref, pub: pub, found: found}
			}
			st.mu.Unlock()
			if err == nil && found {
				bumpRev(st.rev)
			}
		})
	})
}

func (a *App) applyPublishedVersion(id int64, ref preprint.PreprintRef, pub preprint.PublishedVersion) {
	if a == nil || a.st == nil {
		return
	}
	if a.ed.key != "" {
		a.commitEdit(false)
	}
	itemKey := ""
	if d := a.currentDetail(id); d != nil {
		itemKey = preprintItemKey(d)
	}
	err := a.st.EditItem(id, func(data map[string]any) error {
		existingType, _ := data["itemType"].(string)
		existingFields := make(map[string]string, len(data))
		for k, v := range data {
			if sv, ok := v.(string); ok {
				existingFields[k] = sv
			}
		}
		oldCK := existingFields["citationKey"]
		newType, patch := preprint.BuildMergePatch(existingType, existingFields, ref, pub)
		if sc, err := zschema.Load(); err == nil && sc.Type(newType) != nil {
			sc.ChangeType(data, newType)
		} else {
			data["itemType"] = newType
		}
		for k, v := range patch {
			data[k] = v
		}
		if oldCK != "" {
			data["citationKey"] = oldCK
		}
		return nil
	})
	if err != nil {
		a.setStatus(err.Error())
		return
	}

	st := preprintStateOf(a)
	st.mu.Lock()
	if itemKey != "" {
		st.upgraded[itemKey] = true
	}
	st.mu.Unlock()
	bumpRev(st.rev)

	a.refreshItem(id)
	if d := a.currentDetail(id); d != nil && a.ed.item == id {
		a.ed.creators = draftCreators(d)
		a.ed.typeSel = d.Type
		es := a.ed.sig()
		es.creators.Set(slices.Clone(a.ed.creators))
		es.typeSel.Set(d.Type)
	}
}

func preprintHeadline(en bool) string {
	if en {
		return "Published Version Available"
	}
	return "发现正式发表版"
}

func preprintMetaLine(pub preprint.PublishedVersion) string {
	var parts []string
	if j := strings.TrimSpace(pub.Journal); j != "" {
		parts = append(parts, j)
	}
	if d := strings.TrimSpace(pub.Date); d != "" {
		parts = append(parts, d)
	}
	if doi := strings.TrimSpace(pub.DOI); doi != "" {
		parts = append(parts, doi)
	}
	return strings.Join(parts, "  ·  ")
}

func preprintButtonLabel(en bool) string {
	if en {
		return "Update to Published Version"
	}
	return "更新为正式发表版"
}

func (a *App) preprintBanner(curD func() *store.Detail) {
	rev := a.preprintRevSig()
	langRev := a.sig().langRev

	ui.Watch(func() string {
		d := curD()
		if d == nil || d.Deleted {
			return ""
		}
		ref, ok := preprint.DetectPreprint(d.Type, detailFieldsMap(d.Fields))
		if !ok || ref.LookupDOI() == "" {
			return ""
		}
		return preprintCacheKey(d, ref)
	}, func(_, _ string) {
		if d := a.sig().detail.Peek(); d != nil {
			a.maybeCheckPreprint(d)
		}
	})

	lookup := func() (int64, preprint.PreprintRef, preprint.PublishedVersion, bool) {
		rev.Get()
		d := curD()
		if d == nil || d.Deleted || !a.canEditItem(d) {
			return 0, preprint.PreprintRef{}, preprint.PublishedVersion{}, false
		}
		ref, ok := preprint.DetectPreprint(d.Type, detailFieldsMap(d.Fields))
		if !ok || ref.LookupDOI() == "" {
			return 0, preprint.PreprintRef{}, preprint.PublishedVersion{}, false
		}
		st := preprintStateOf(a)
		st.mu.RLock()
		upgraded := st.upgraded[preprintItemKey(d)]
		hit, exists := st.results[preprintCacheKey(d, ref)]
		st.mu.RUnlock()
		if upgraded || !exists || !hit.found {
			return 0, preprint.PreprintRef{}, preprint.PublishedVersion{}, false
		}
		return d.ID, hit.ref, hit.pub, true
	}

	ui.Show(func() bool {
		_, _, _, ok := lookup()
		return ok
	}, func() {
		ui.Row().Style(
			s.NoShrink(true),
			s.Margin(spaceGroup, spaceInset, 0, spaceInset),
			s.Padding(spacePair, spacePair),
			s.Gap(spaceGroup),
			s.Align(s.Center),
			s.Radius(8),
			s.Background(marginStyle.AccentSoft),
			s.BorderWidth(1),
			s.BorderColor(marginStyle.Accent),
		).Children(func() {
			ui.Icon(icons.Get("book-open")).Style(
				s.FontSize(15),
				s.TextColor(marginStyle.Accent),
				s.NoShrink(true),
			)
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(spaceTight)).Children(func() {
				ui.Text(func() string {
					langRev.Get()
					return preprintHeadline(i18n.Current() == i18n.EnUS)
				}).Style(
					s.FontSize(12.5),
					s.FontWeight(600),
					s.LineHeight(1.35),
					s.TextColor(marginStyle.Accent),
				)
				ui.Show(func() bool {
					_, _, pub, ok := lookup()
					return ok && preprintMetaLine(pub) != ""
				}, func() {
					ui.Text(func() string {
						_, _, pub, ok := lookup()
						if !ok {
							return ""
						}
						return preprintMetaLine(pub)
					}).Style(
						s.FontSize(11.5),
						s.LineHeight(1.4),
						s.TextColor(marginStyle.Ink),
						s.SingleLine(true),
					)
				})
			})
			ui.ButtonBase().Key("preprint-upgrade").
				Style(
					s.NoShrink(true),
					s.Padding(spaceTight, spaceGroup),
					s.Radius(6),
					s.Background(s.Palette.Accent),
					s.TextColor(s.Palette.AccentText),
					hoverFade(s.Background(s.Palette.AccentHover)),
				).
				OnClick(func() {
					id, ref, pub, ok := lookup()
					if !ok {
						return
					}
					a.applyPublishedVersion(id, ref, pub)
				}).
				Children(func() {
					ui.Text(func() string {
						langRev.Get()
						return preprintButtonLabel(i18n.Current() == i18n.EnUS)
					}).Style(
						s.FontSize(11.5),
						s.FontWeight(500),
						s.TextColor(s.Palette.AccentText),
						s.SingleLine(true),
					)
				})
		})
	})
}
