package app

import (
	"context"
	"fmt"
	"sync"

	"gotero/internal/connector"
)

type appConnectorSelection struct {
	app      *App
	mu       sync.Mutex
	override string
	atScope  scope
}

func (a *App) newConnectorSelection() *appConnectorSelection {
	return &appConnectorSelection{app: a}
}

func (s *appConnectorSelection) SelectedTarget(ctx context.Context) (connector.Target, error) {
	cur := s.app.currentScope()
	s.mu.Lock()
	override := ""
	if s.override != "" && s.atScope == cur {
		override = s.override
	}
	s.mu.Unlock()

	if override != "" {
		if t, err := s.app.st.ResolveTarget(ctx, override); err == nil {
			return t, nil
		}
	}
	if cur.kind == "coll" && cur.id > 0 {
		if t, err := s.app.st.ResolveTarget(ctx, fmt.Sprintf("C%d", cur.id)); err == nil {
			return t, nil
		}
	}
	libs, err := s.app.st.Libraries(ctx)
	if err != nil {
		return connector.Target{}, err
	}
	for _, l := range libs {
		if l.Type == connector.LibraryTypeUser && l.Editable {
			return connector.Target{Library: l, Editable: true}, nil
		}
	}
	if len(libs) > 0 {
		return s.app.st.ResolveTarget(ctx, libs[0].TreeViewID())
	}
	return connector.Target{}, connector.ErrNotFound
}

func (s *appConnectorSelection) SelectTarget(_ context.Context, treeViewID string) error {
	cur := s.app.currentScope()
	s.mu.Lock()
	s.override = treeViewID
	s.atScope = cur
	s.mu.Unlock()
	return nil
}
