package store

import (
	"context"

	"gotero/internal/reader"
	"gotero/internal/sync"
)

func (s *Store) ReaderCustomThemes() ([]reader.CustomTheme, error) {
	set, ok, err := s.GetSetting(context.Background(), s.userLibrary(), reader.CustomThemesSetting)
	if err != nil || !ok {
		return nil, err
	}
	return reader.ParseCustomThemes(set.Value), nil
}

func (s *Store) SaveReaderCustomThemes(themes []reader.CustomTheme) error {
	ctx := context.Background()
	lib := s.userLibrary()
	cur, _, err := s.GetSetting(ctx, lib, reader.CustomThemesSetting)
	if err != nil {
		return err
	}
	if len(themes) == 0 {
		return s.DeleteSetting(ctx, lib, reader.CustomThemesSetting)
	}
	return s.PutSetting(ctx, lib, reader.CustomThemesSetting, sync.Setting{Value: themes, Version: cur.Version, Synced: false})
}
