package reader

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
)

var ErrNotFound = errors.New("reader: not found")

type LibraryStore interface {
	Attachment(ctx context.Context, key string) (Attachment, error)
	OpenAttachment(ctx context.Context, key string) (io.ReadSeekCloser, error)
}

type AnnotationStore interface {
	Annotation(ctx context.Context, key string) (Annotation, error)
	Annotations(ctx context.Context, attachmentKey string) ([]Annotation, error)
	SaveAnnotation(ctx context.Context, a Annotation) error
	DeleteAnnotation(ctx context.Context, key string) error
}

type ViewStateStore interface {
	ViewState(ctx context.Context, attachmentKey string) (json.RawMessage, error)
	SaveViewState(ctx context.Context, attachmentKey string, state json.RawMessage) error
}

type ImageStore interface {
	AnnotationImage(ctx context.Context, key string) ([]byte, error)
	SaveAnnotationImage(ctx context.Context, key string, png []byte) error
}

type MemoryAnnotations struct {
	mu     sync.Mutex
	byKey  map[string]Annotation
	images map[string][]byte
	states map[string]json.RawMessage
}

func NewMemoryAnnotations() *MemoryAnnotations {
	return &MemoryAnnotations{
		byKey:  map[string]Annotation{},
		images: map[string][]byte{},
		states: map[string]json.RawMessage{},
	}
}

func (m *MemoryAnnotations) Annotation(ctx context.Context, key string) (Annotation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.byKey[key]
	if !ok {
		return Annotation{}, ErrNotFound
	}
	return a, nil
}

func (m *MemoryAnnotations) Annotations(ctx context.Context, attachmentKey string) ([]Annotation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Annotation, 0, len(m.byKey))
	for _, a := range m.byKey {
		if a.Data.ParentItem == attachmentKey && !a.Data.Deleted {
			out = append(out, a)
		}
	}
	slices.SortFunc(out, func(a, b Annotation) int {
		return strings.Compare(a.Data.AnnotationSortIndex, b.Data.AnnotationSortIndex)
	})
	return out, nil
}

func (m *MemoryAnnotations) SaveAnnotation(ctx context.Context, a Annotation) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.byKey[a.Key] = a
	return nil
}

func (m *MemoryAnnotations) DeleteAnnotation(ctx context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.byKey, key)
	delete(m.images, key)
	return nil
}

func (m *MemoryAnnotations) AnnotationImage(ctx context.Context, key string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.images[key]
	if !ok {
		return nil, ErrNotFound
	}
	return b, nil
}

func (m *MemoryAnnotations) SaveAnnotationImage(ctx context.Context, key string, png []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.images[key] = slices.Clone(png)
	return nil
}

func (m *MemoryAnnotations) ViewState(ctx context.Context, attachmentKey string) (json.RawMessage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.states[attachmentKey]
	if !ok {
		return nil, ErrNotFound
	}
	return s, nil
}

func (m *MemoryAnnotations) SaveViewState(ctx context.Context, attachmentKey string, state json.RawMessage) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.states[attachmentKey] = slices.Clone(state)
	return nil
}
