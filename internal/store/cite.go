package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"gotero/internal/cite"
)

var _ cite.StyleStore = (*Store)(nil)

func (s *Store) List(ctx context.Context) ([]*cite.Style, error) {
	r, err := s.Query(`SELECT id, title, class, version, default_locale, parent, url, updated, categories, has_bibliography, hidden, filename, xml
		FROM styles ORDER BY title COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	out := make([]*cite.Style, 0, r.Len())
	for r.Next() {
		style := &cite.Style{
			ID:              r.Str("id"),
			Title:           r.Str("title"),
			Class:           r.Str("class"),
			Version:         r.Str("version"),
			DefaultLocale:   r.Str("default_locale"),
			Parent:          r.Str("parent"),
			URL:             r.Str("url"),
			Updated:         r.Str("updated"),
			HasBibliography: r.Int("has_bibliography") != 0,
			Hidden:          r.Int("hidden") != 0,
			FileName:        r.Str("filename"),
			XML:             r.Str("xml"),
		}
		if raw := r.Str("categories"); raw != "" {
			_ = json.Unmarshal([]byte(raw), &style.Categories)
		}
		out = append(out, style)
	}
	return out, nil
}

func (s *Store) Get(ctx context.Context, id string) (*cite.Style, error) {
	styles, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	for _, style := range styles {
		if style.ID == id {
			return style, nil
		}
	}
	return nil, cite.ErrStyleNotFound
}

func (s *Store) Put(ctx context.Context, style *cite.Style) error {
	if style == nil {
		return fmt.Errorf("store: nil style")
	}
	categories, _ := json.Marshal(style.Categories)
	return s.Exec(`INSERT OR REPLACE INTO styles(id, title, class, version, default_locale, parent, url, updated, categories, has_bibliography, hidden, filename, xml)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		style.ID, style.Title, style.Class, style.Version, style.DefaultLocale, style.Parent, style.URL, style.Updated,
		string(categories), boolInt(style.HasBibliography), boolInt(style.Hidden), style.FileName, style.XML)
}

func (s *Store) Delete(ctx context.Context, id string) error {
	return s.Exec(`DELETE FROM styles WHERE id=?`, id)
}

func (s *Store) Count(table string) (int, error) {
	if strings.TrimSpace(table) == "" {
		return 0, fmt.Errorf("store: empty table")
	}
	r, err := s.Query(`SELECT count(*) AS n FROM ` + table)
	if err != nil {
		return 0, err
	}
	if r.Next() {
		return int(r.Int("n")), nil
	}
	return 0, nil
}
