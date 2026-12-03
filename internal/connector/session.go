package connector

import (
	"context"
	"errors"
	"sync"
	"time"
)

var ErrSessionExists = errors.New("connector: session exists")

const (
	sessionTTL        = 10 * time.Minute
	sessionTTLShort   = time.Minute
	sessionGCSessions = 10
)

type SaveSession struct {
	ID      string
	Action  string
	Created time.Time

	URI   string
	Proxy map[string]any

	mu          sync.Mutex
	items       map[string]Item
	noteItems   map[string]string
	targetID    string
	tags        []string
	note        string
	recognized  *Item
	recognizeCh chan struct{}
}

func newSaveSession(id, action string) *SaveSession {
	return &SaveSession{
		ID:        id,
		Action:    action,
		Created:   time.Now(),
		items:     map[string]Item{},
		noteItems: map[string]string{},
	}
}

func (s *SaveSession) AddItem(connectorKey string, item Item) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items[connectorKey] = item
}

func (s *SaveSession) Item(connectorKey string) (Item, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.items[connectorKey]
	return item, ok
}

func (s *SaveSession) ConnectorKeys() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.items))
	for k := range s.items {
		out = append(out, k)
	}
	return out
}

func (s *SaveSession) StartRecognition() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.recognizeCh == nil {
		s.recognizeCh = make(chan struct{})
	}
}

func (s *SaveSession) FinishRecognition(item *Item) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recognized = item
	if s.recognizeCh != nil {
		close(s.recognizeCh)
		s.recognizeCh = nil
	}
}

func (s *SaveSession) WaitRecognition(ctx context.Context) (Item, bool) {
	s.mu.Lock()
	ch := s.recognizeCh
	s.mu.Unlock()
	if ch != nil {
		select {
		case <-ch:
		case <-ctx.Done():
			return Item{}, false
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.recognized == nil {
		return Item{}, false
	}
	return *s.recognized, true
}

func (s *SaveSession) Update(ctx context.Context, st Store, sel Selection, targetID string, tags []string, note string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	target, err := st.ResolveTarget(ctx, targetID)
	if err != nil {
		return err
	}
	s.targetID = targetID
	s.tags = append([]string(nil), tags...)
	s.note = note

	if sel != nil {
		_ = sel.SelectTarget(ctx, targetID)
	}

	keys := make([]string, 0, len(s.items))
	for key := range s.items {
		keys = append(keys, key)
	}
	for _, key := range keys {
		updated, err := s.updateItem(ctx, st, s.items[key], target)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				continue
			}
			return err
		}
		s.items[key] = updated
	}
	return nil
}

func (s *SaveSession) updateItem(ctx context.Context, st Store, item Item, target Target) (Item, error) {
	if item.Data.ParentItem != "" {
		parent, err := st.Item(ctx, item.Library.ID, item.Data.ParentItem)
		if err != nil {
			return Item{}, err
		}
		item = parent
	}

	if item.Library.ID != target.Library.ID {
		moved, err := st.MoveItem(ctx, item, target.Library.ID)
		if err != nil {
			return Item{}, err
		}
		if noteKey, ok := s.noteItems[item.Key]; ok {
			delete(s.noteItems, item.Key)
			s.noteItems[moved.Key] = noteKey
		}
		item = moved
	}

	data := item.Data.Clone()
	data.Tags = mergeTags(data.Tags, s.tags)
	if target.Collection != nil {
		data.Collections = []string{target.Collection.Key}
	} else {
		data.Collections = nil
	}

	saved, err := st.SaveItems(ctx, target.Library.ID, []ItemData{data})
	if err != nil {
		return Item{}, err
	}
	item = saved[0]

	if err := s.updateNote(ctx, st, item); err != nil {
		return Item{}, err
	}
	return item, nil
}

func (s *SaveSession) updateNote(ctx context.Context, st Store, item Item) error {
	if s.note != "" {
		noteData := ItemData{
			ItemType:   ItemTypeNote,
			ParentItem: item.Key,
			Note:       s.note,
		}
		if existing, ok := s.noteItems[item.Key]; ok {
			noteData.Key = existing
		} else {
			noteData.Key = newKey()
		}
		saved, err := st.SaveItems(ctx, item.Library.ID, []ItemData{noteData})
		if err != nil {
			return err
		}
		s.noteItems[item.Key] = saved[0].Key
		return nil
	}
	if existing, ok := s.noteItems[item.Key]; ok {
		if err := st.DeleteItem(ctx, item.Library.ID, existing); err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		delete(s.noteItems, item.Key)
	}
	return nil
}

func mergeTags(automatic []Tag, tags []string) []Tag {
	kept := make([]Tag, 0, len(automatic)+len(tags))
	for _, t := range automatic {
		if t.Type == 1 {
			kept = append(kept, t)
		}
	}
	return append(kept, splitTags(tags)...)
}

type SessionManager struct {
	mu        sync.Mutex
	sessions  map[string]*SaveSession
	shortTTL  time.Duration
	longTTL   time.Duration
	threshold int
}

func NewSessionManager() *SessionManager {
	return &SessionManager{
		sessions:  map[string]*SaveSession{},
		shortTTL:  sessionTTLShort,
		longTTL:   sessionTTL,
		threshold: sessionGCSessions,
	}
}

func (m *SessionManager) Create(id, action string) (*SaveSession, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id == "" {
		id = newKey()
	}
	if _, ok := m.sessions[id]; ok {
		return nil, ErrSessionExists
	}
	s := newSaveSession(id, action)
	m.sessions[id] = s
	m.gcLocked()
	return s, nil
}

func (m *SessionManager) Get(id string) (*SaveSession, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	return s, ok
}

func (m *SessionManager) Remove(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sessions, id)
}

func (m *SessionManager) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sessions)
}

func (m *SessionManager) gcLocked() {
	ttl := m.longTTL
	if len(m.sessions) >= m.threshold {
		ttl = m.shortTTL
	}
	cutoff := time.Now().Add(-ttl)
	for id, s := range m.sessions {
		if s.Created.Before(cutoff) {
			delete(m.sessions, id)
		}
	}
}
