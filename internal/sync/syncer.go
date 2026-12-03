package sync

import (
	"context"
	"errors"
)

type Syncer struct {
	Engine   *Engine
	Files    *FileSyncer
	FullText *FullTextSyncer
}

func (s *Syncer) Sync(ctx context.Context, lib Library) (*Report, error) {
	if s.Engine == nil {
		return nil, errors.New("sync: engine required")
	}
	if s.Files != nil && s.Files.mode() == FileModeWebDAV {
		s.Engine.IncludeStorageProperties = true
	}
	report, err := s.Engine.Run(ctx, lib)
	if err != nil {
		return report, err
	}
	if s.Files != nil {
		fileReport, err := s.Files.Sync(ctx, lib)
		report.Files = fileReport
		if err != nil {
			return report, err
		}
	}
	if s.FullText != nil {
		fullTextReport, err := s.FullText.Sync(ctx, lib)
		report.FullText = fullTextReport
		if err != nil {
			return report, err
		}
	}
	version, _ := s.Engine.Store.LibraryVersion(ctx, lib)
	report.LibraryVersion = version
	return report, nil
}
