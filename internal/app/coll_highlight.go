package app

import (
	"fmt"
	"maps"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
)

type collHighlightData struct {
	manual *ui.Signal[bool]
	modAlt *ui.Signal[bool]
	keys   *ui.Signal[map[string]bool]
}

type collHighlightInput struct {
	alt     bool
	manual  bool
	selID   int64
	chosen  int
	colls   int
	navRev  int
	navOpen int
	detail  *store.Detail
}

func (a collHighlightInput) equal(b collHighlightInput) bool {
	return a.alt == b.alt &&
		a.manual == b.manual &&
		a.selID == b.selID &&
		a.chosen == b.chosen &&
		a.colls == b.colls &&
		a.navRev == b.navRev &&
		a.navOpen == b.navOpen &&
		a.detail == b.detail
}

var (
	collHighlightMu  sync.Mutex
	collHighlightMap = map[*App]*collHighlightData{}
)

func (a *App) collHighlight() *collHighlightData {
	collHighlightMu.Lock()
	defer collHighlightMu.Unlock()
	if st, ok := collHighlightMap[a]; ok {
		return st
	}
	st := &collHighlightData{
		manual: ui.NewSignal(false),
		modAlt: ui.NewSignal(false),
		keys:   ui.NewSignalFunc[map[string]bool](nil, maps.Equal),
	}
	collHighlightMap[a] = st
	return st
}

func (a *App) setCollectionHighlight(on bool) {
	st := a.collHighlight()
	st.manual.Set(on)
	a.applyCollectionHighlight(on || st.modAlt.Peek())
}

func (a *App) collHighlightKeys() map[string]bool {
	return maps.Clone(a.collHighlight().keys.Peek())
}

func (a *App) collHighlighted(k string) func() bool {
	if !strings.HasPrefix(k, "coll:") {
		return func() bool { return false }
	}
	keysSig := a.collHighlight().keys
	return func() bool {
		return keysSig.Get()[k]
	}
}

func (a *App) observeCollectionHighlightInput(ev ui.InputEvent) {
	if ev.Code != ui.CodeAltLeft && ev.Code != ui.CodeAltRight {
		return
	}
	st := a.collHighlight()
	switch ev.Kind {
	case ui.InputKeyDown:
		st.modAlt.Set(true)
		a.applyCollectionHighlight(true)
	case ui.InputKeyUp:
		if ev.Mods&ui.Alt == 0 {
			st.modAlt.Set(false)
			a.applyCollectionHighlight(st.manual.Peek())
		}
	}
}

func (a *App) bindCollectionHighlight() {
	c := ui.Current()
	st := a.collHighlight()
	ui.WatchFunc(func() collHighlightInput {
		openKeys := a.lv().navOpen.Keys()
		return collHighlightInput{
			alt:     c.Modifiers()&ui.Alt != 0,
			manual:  st.manual.Get(),
			selID:   a.sig().selID.Get(),
			chosen:  a.lv().chosen.Len(),
			colls:   len(a.sig().colls.Get()),
			navRev:  a.lv().navRev.Get(),
			navOpen: len(openKeys),
			detail:  a.sig().detail.Get(),
		}
	}, func(in, prev collHighlightInput) {
		if in.alt != prev.alt {
			st.modAlt.Set(in.alt)
		}
		a.applyCollectionHighlight(st.modAlt.Peek() || in.manual)
	}, collHighlightInput.equal)
}

func (a *App) applyCollectionHighlight(on bool) {
	st := a.collHighlight()
	if !on || a.st == nil {
		if len(st.keys.Peek()) > 0 {
			st.keys.Set(nil)
		}
		return
	}
	ids := a.chosenIDs()
	if len(ids) == 0 {
		if len(st.keys.Peek()) > 0 {
			st.keys.Set(nil)
		}
		return
	}
	parentOf := map[int64]int64{}
	for _, c := range a.sig().colls.Peek() {
		if c.Parent != 0 {
			parentOf[c.ID] = c.Parent
		}
	}
	navOpen := a.lv().navOpen
	next := map[string]bool{}
	seenItem := map[int64]bool{}
	for _, id := range ids {
		target := id
		if k, ok := a.kid[id]; ok && k.Parent != 0 {
			target = k.Parent
		}
		if seenItem[target] {
			continue
		}
		seenItem[target] = true
		colls, err := a.st.ItemCollections(target)
		if err != nil {
			continue
		}
		for _, cid := range colls {
			next[fmt.Sprintf("coll:%d", cid)] = true
			var collapsed int64
			for p := parentOf[cid]; p != 0; p = parentOf[p] {
				if !navOpen.PeekHas(fmt.Sprintf("coll:%d", p)) {
					collapsed = p
				}
			}
			if collapsed != 0 {
				next[fmt.Sprintf("coll:%d", collapsed)] = true
			}
		}
	}
	if len(next) == 0 {
		next = nil
	}
	st.keys.Set(next)
}
