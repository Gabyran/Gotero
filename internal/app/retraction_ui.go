package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
	"gotero/internal/icons"
	"gotero/internal/retraction"
	"gotero/internal/store"
	"gotero/model"
)

const (
	defaultRetractionFeedURL  = "https://gitlab.com/crossref/retraction-watch-data/-/raw/main/retraction_watch.csv"
	retractionSyncFreshWindow = 24 * time.Hour
)

type retractionAppState struct {
	mu        sync.RWMutex
	idx       *retraction.Index
	sourceURL string
	rev       *ui.Signal[int]
}

var (
	retractionMu  sync.Mutex
	retractionMap = map[*App]*retractionAppState{}
)

func retractionStateOf(a *App) *retractionAppState {
	if a != nil {
		a = a.hostApp()
	}
	retractionMu.Lock()
	defer retractionMu.Unlock()
	st := retractionMap[a]
	if st == nil {
		st = &retractionAppState{
			rev: ui.NewSignal(0),
		}
		retractionMap[a] = st
	}
	return st
}

func (a *App) retractionRevSig() *ui.Signal[int] {
	return retractionStateOf(a).rev
}

func (a *App) setRetractionSourceURL(rawURL string) {
	st := retractionStateOf(a)
	st.mu.Lock()
	st.sourceURL = strings.TrimSpace(rawURL)
	st.mu.Unlock()
}

func (a *App) retractionSourceURL() string {
	st := retractionStateOf(a)
	st.mu.RLock()
	u := st.sourceURL
	st.mu.RUnlock()
	if u != "" {
		return u
	}
	return defaultRetractionFeedURL
}

func (a *App) setRetractionIndex(idx *retraction.Index) {
	st := retractionStateOf(a)
	st.mu.Lock()
	st.idx = idx
	st.mu.Unlock()
	bumpRev(st.rev)
}

func (a *App) retractionIndex() *retraction.Index {
	st := retractionStateOf(a)
	st.mu.RLock()
	idx := st.idx
	st.mu.RUnlock()
	return idx
}

func (a *App) startRetractionSync() {
	if a == nil || a.dir == "" {
		return
	}
	url := a.retractionSourceURL()
	cachePath := filepath.Join(a.dir, "retraction-cache.json")
	a.bg(func() {
		idx := retraction.NewIndex()
		if info, err := os.Stat(cachePath); err == nil {
			_ = idx.LoadCache(cachePath)
			if idx.Len() > 0 && time.Since(info.ModTime()) < retractionSyncFreshWindow {
				a.onUI(func() { a.setRetractionIndex(idx) })
				return
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		_ = idx.Sync(ctx, url, cachePath)
		if idx.Len() > 0 {
			a.onUI(func() { a.setRetractionIndex(idx) })
		}
	})
}

func detailFieldsMap(fs []model.Field) map[string]string {
	if len(fs) == 0 {
		return nil
	}
	out := make(map[string]string, len(fs))
	for _, f := range fs {
		if f.Value != "" {
			out[f.Name] = f.Value
		}
	}
	return out
}

func formatRetractionReason(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	parts := strings.Split(raw, ";")
	cleaned := make([]string, 0, len(parts))
	for _, part := range parts {
		p := strings.TrimSpace(part)
		p = strings.TrimLeft(p, "+")
		p = strings.TrimSpace(p)
		if p != "" {
			cleaned = append(cleaned, p)
		}
	}
	return strings.Join(cleaned, "; ")
}

func retractionHeadline(nature string, en bool) string {
	nature = strings.TrimSpace(nature)
	if en {
		if nature == "" {
			return "Retraction Warning"
		}
		return "Retraction Warning · " + nature
	}
	if nature == "" {
		return "撤稿预警"
	}
	return "撤稿预警 · " + nature
}

func retractionMetaLine(rec retraction.Record, en bool) string {
	var parts []string
	if d := strings.TrimSpace(rec.RetractionDate); d != "" {
		if en {
			parts = append(parts, "Date: "+d)
		} else {
			parts = append(parts, "撤稿日期: "+d)
		}
	}
	if reason := formatRetractionReason(rec.Reason); reason != "" {
		if en {
			parts = append(parts, "Reason: "+reason)
		} else {
			parts = append(parts, "原因: "+reason)
		}
	}
	return strings.Join(parts, "  ·  ")
}

func (a *App) retractionBanner(curD func() *store.Detail) {
	rev := a.retractionRevSig()
	langRev := a.sig().langRev

	lookup := func() (retraction.Record, bool) {
		rev.Get()
		d := curD()
		if d == nil {
			return retraction.Record{}, false
		}
		idx := a.retractionIndex()
		if idx == nil {
			return retraction.Record{}, false
		}
		return idx.LookupFields(detailFieldsMap(d.Fields))
	}

	ui.Show(func() bool {
		_, ok := lookup()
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
					rec, ok := lookup()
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
					rec, ok := lookup()
					return ok && retractionMetaLine(rec, i18n.Current() == i18n.EnUS) != ""
				}, func() {
					ui.Text(func() string {
						langRev.Get()
						rec, ok := lookup()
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
		})
	})
}
