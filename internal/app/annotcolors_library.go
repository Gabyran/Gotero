//go:build mygo_v0_pending

package app

import (
	"context"
	"strings"

	"gotero/internal/reader"
)

type annotColorChange struct {
	Key   string
	Color string
}

type annotColorUsage struct {
	Color    string
	Total    int
	Writable int
}

const annotColorUsageQuery = `SELECT a.color AS color, count(*) AS n,
	sum(CASE WHEN a.external=0 AND (l.type IS NULL OR l.type='user') THEN 1 ELSE 0 END) AS w
	FROM annotations a
	JOIN items i ON i.id=a.item
	JOIN items p ON p.id=a.parent
	LEFT JOIN libraries l ON l.id=i.library
	WHERE i.deleted=0 AND p.deleted=0
	GROUP BY a.color ORDER BY a.color`

const annotColorWritableQuery = `SELECT i.key AS key FROM annotations a
	JOIN items i ON i.id=a.item
	JOIN items p ON p.id=a.parent
	LEFT JOIN libraries l ON l.id=i.library
	WHERE i.deleted=0 AND p.deleted=0 AND lower(a.color)=? AND a.external=0
	AND (l.type IS NULL OR l.type='user')
	ORDER BY i.key`

func (a *App) annotColorUsage() ([]annotColorUsage, error) {
	rows, err := a.st.Query(annotColorUsageQuery)
	if err != nil {
		return nil, err
	}
	var out []annotColorUsage
	for rows.Next() {
		out = append(out, annotColorUsage{
			Color:    rows.Str("color"),
			Total:    int(rows.Int("n")),
			Writable: int(rows.Int("w")),
		})
	}
	return out, nil
}

func (a *App) annotColorKeys(color string) ([]string, error) {
	hex, ok := reader.ParseAnnotColorHex(color)
	if !ok {
		hex = strings.ToLower(strings.TrimSpace(color))
	}
	rows, err := a.st.Query(annotColorWritableQuery, hex)
	if err != nil {
		return nil, err
	}
	var keys []string
	for rows.Next() {
		keys = append(keys, rows.Str("key"))
	}
	return keys, nil
}

func (a *App) setLibraryAnnotColor(keys []string, color string) ([]annotColorChange, error) {
	ctx := context.Background()
	changes := make([]annotColorChange, 0, len(keys))
	for _, key := range keys {
		annot, err := a.st.Annotation(ctx, key)
		if err != nil {
			continue
		}
		before := annot.Data.AnnotationColor
		if strings.EqualFold(strings.TrimSpace(before), color) {
			continue
		}
		annot.Data.AnnotationColor = color
		annot.Data.DateModified = isoNow()
		if err := a.st.SaveAnnotation(ctx, annot); err != nil {
			return changes, err
		}
		changes = append(changes, annotColorChange{Key: key, Color: before})
	}
	a.reloadAnnotColors()
	return changes, nil
}

func (a *App) recolorLibraryAnnots(from, to string) (int, int, []annotColorChange, error) {
	keys, err := a.annotColorKeys(from)
	if err != nil {
		return 0, 0, nil, err
	}
	usage, err := a.annotColorUsage()
	if err != nil {
		return 0, 0, nil, err
	}
	total := 0
	for _, u := range usage {
		if strings.EqualFold(strings.TrimSpace(u.Color), from) {
			total += u.Total
		}
	}
	changes, err := a.setLibraryAnnotColor(keys, to)
	return len(changes), max(0, total-len(keys)), changes, err
}

func (a *App) undoLibraryRecolor(changes []annotColorChange) int {
	ctx := context.Background()
	done := 0
	for i := len(changes) - 1; i >= 0; i-- {
		ch := changes[i]
		annot, err := a.st.Annotation(ctx, ch.Key)
		if err != nil {
			continue
		}
		annot.Data.AnnotationColor = ch.Color
		annot.Data.DateModified = isoNow()
		if err := a.st.SaveAnnotation(ctx, annot); err != nil {
			continue
		}
		done++
	}
	a.reloadAnnotColors()
	return done
}

func annotColorNormalized(s string) string {
	if hex, ok := reader.ParseAnnotColorHex(s); ok {
		return hex
	}
	return strings.ToLower(strings.TrimSpace(s))
}

func annotColorUsageFor(list []annotColorUsage, color string) annotColorUsage {
	want := annotColorNormalized(color)
	for _, u := range list {
		if annotColorNormalized(u.Color) == want {
			return u
		}
	}
	return annotColorUsage{}
}

func annotColorUsageOrder(list []reader.AnnotColor, usage []annotColorUsage) []string {
	out := make([]string, 0, len(usage))
	seen := make(map[string]bool, len(usage))
	for _, col := range list {
		for _, u := range usage {
			key := annotColorNormalized(u.Color)
			if key == col.Value && !seen[key] {
				out = append(out, u.Color)
				seen[key] = true
			}
		}
	}
	var extra []string
	for _, u := range usage {
		key := annotColorNormalized(u.Color)
		if seen[key] {
			continue
		}
		seen[key] = true
		extra = append(extra, u.Color)
	}
	return append(out, extra...)
}
