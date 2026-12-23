package app

import (
	"context"
	"sync"

	"gotero/internal/connector"
	"gotero/internal/importer"
	"gotero/internal/store"
)

type itemLock struct {
	mu   sync.Mutex
	refs int
}

type fulltextState struct {
	mu      sync.Mutex
	src     importer.FileTextSource
	queue   []int64
	queued  map[int64]bool
	running bool
	locks   map[int64]*itemLock
}

func (a *App) lockFullTextItem(id int64) func() {
	if id == 0 {
		return func() {}
	}
	a.ft.mu.Lock()
	if a.ft.locks == nil {
		a.ft.locks = map[int64]*itemLock{}
	}
	l := a.ft.locks[id]
	if l == nil {
		l = &itemLock{}
		a.ft.locks[id] = l
	}
	l.refs++
	a.ft.mu.Unlock()
	l.mu.Lock()
	return func() {
		l.mu.Unlock()
		a.ft.mu.Lock()
		l.refs--
		if l.refs == 0 {
			delete(a.ft.locks, id)
		}
		a.ft.mu.Unlock()
	}
}

func (a *App) fulltextSource() importer.FileTextSource {
	if a.ft.src != nil {
		return a.ft.src
	}
	return importer.EngineFileTextSource(a.nativeEngine())
}

func (a *App) queueFullText(item int64) {
	if item == 0 {
		return
	}
	a.ft.mu.Lock()
	if a.ft.queued == nil {
		a.ft.queued = map[int64]bool{}
	}
	if a.ft.queued[item] {
		a.ft.mu.Unlock()
		return
	}
	a.ft.queued[item] = true
	a.ft.queue = append(a.ft.queue, item)
	if a.ft.running {
		a.ft.mu.Unlock()
		return
	}
	a.ft.running = true
	a.ft.mu.Unlock()
	a.bg(a.drainFullTextQueue)
}

func (a *App) queueFullTextKey(key string) {
	item := a.itemIDByKey(key)
	if item != 0 {
		a.queueFullText(item)
	}
}

func (a *App) itemIDByKey(key string) int64 {
	if key == "" {
		return 0
	}
	r, err := a.st.Query(`SELECT id FROM items WHERE key=? AND deleted=0`, key)
	if err != nil || !r.Next() {
		return 0
	}
	return r.Int("id")
}

func (a *App) drainFullTextQueue() {
	src := a.fulltextSource()
	for {
		a.ft.mu.Lock()
		if len(a.ft.queue) == 0 {
			a.ft.running = false
			a.ft.mu.Unlock()
			return
		}
		item := a.ft.queue[0]
		a.ft.queue = a.ft.queue[1:]
		a.ft.mu.Unlock()
		unlock := a.lockFullTextItem(item)
		_ = importer.ExtractAttachment(context.Background(), a.st, item, src)
		unlock()
		a.ft.mu.Lock()
		delete(a.ft.queued, item)
		a.ft.mu.Unlock()
	}
}

type fullTextStore struct {
	*store.Store
	app *App
}

func (s fullTextStore) SaveFile(ctx context.Context, attachmentKey string, f connector.File) error {
	if err := s.Store.SaveFile(ctx, attachmentKey, f); err != nil {
		return err
	}
	s.app.queueFullTextKey(attachmentKey)
	return nil
}
