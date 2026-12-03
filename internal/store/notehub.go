package store

import (
	"sort"
	"strings"

	"gotero/model"
)

type HubFilter struct {
	Library int
	Item    int64
	Kind    string
	Color   string
	Tag     string
	Query   string
	Since   string
}

type HubRow struct {
	Kind       string
	ID         int64
	GroupID    int64
	GroupTitle string
	Title      string
	Text       string
	Comment    string
	Color      string
	Page       string
	Type       int
	Date       string
	Tags       []string
	Parent     int64
	Attachment int64
}

func annotationKindName(typ int) string {
	switch typ {
	case 1:
		return "highlight"
	case 2:
		return "annotation-note"
	case 3:
		return "image"
	case 4:
		return "ink"
	case 5:
		return "underline"
	case 6:
		return "text"
	}
	return "annotation"
}

func (s *Store) HubRows(f HubFilter) ([]HubRow, error) {
	lib := f.Library
	if lib == 0 {
		lib = int(s.defaultLibrary())
	}
	var out []HubRow
	nr, err := s.Query(`SELECT i.id AS id, i.title AS title, i.modified AS date, n.parent AS parent, n.html AS html,
		COALESCE(p.id, 0) AS pid, COALESCE(p.title, '') AS ptitle
		FROM notes n JOIN items i ON i.id=n.item
		LEFT JOIN items p ON p.id=n.parent
		WHERE i.deleted=0 AND i.library=?`, lib)
	if err != nil {
		return nil, err
	}
	for nr.Next() {
		group, groupTitle := nr.Int("pid"), nr.Str("ptitle")
		title := nr.Str("title")
		if group == 0 {
			group = nr.Int("id")
			groupTitle = title
			if strings.TrimSpace(groupTitle) == "" {
				groupTitle = "独立笔记"
			}
		}
		out = append(out, HubRow{
			Kind:       "note",
			ID:         nr.Int("id"),
			GroupID:    group,
			GroupTitle: groupTitle,
			Title:      title,
			Text:       model.StripHTML(nr.Str("html")),
			Date:       nr.Str("date"),
			Parent:     nr.Int("parent"),
		})
	}
	ar, err := s.Query(`SELECT i.id AS id, i.added AS date, a.parent AS att, COALESCE(att.title, '') AS atitle,
		COALESCE(t.id, 0) AS gid, COALESCE(t.title, '') AS gtitle, COALESCE(att.parent, 0) AS tparent,
		a.type AS typ, a.text AS text, a.comment AS comment, a.color AS color, a.page AS page
		FROM annotations a JOIN items i ON i.id=a.item
		JOIN items att ON att.id=a.parent AND att.deleted=0
		LEFT JOIN items t ON t.id=att.parent AND t.deleted=0
		WHERE i.deleted=0 AND i.library=?`, lib)
	if err != nil {
		return nil, err
	}
	for ar.Next() {
		group, groupTitle := ar.Int("tparent"), ar.Str("gtitle")
		if group == 0 {
			group, groupTitle = ar.Int("att"), ar.Str("atitle")
		}
		out = append(out, HubRow{
			Kind:       "annotation",
			ID:         ar.Int("id"),
			GroupID:    group,
			GroupTitle: groupTitle,
			Title:      groupTitle,
			Text:       ar.Str("text"),
			Comment:    ar.Str("comment"),
			Color:      ar.Str("color"),
			Page:       ar.Str("page"),
			Type:       int(ar.Int("typ")),
			Date:       ar.Str("date"),
			Attachment: ar.Int("att"),
		})
	}
	if err := s.hubTags(out); err != nil {
		return nil, err
	}
	out = filterHubRows(out, f)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].GroupTitle != out[j].GroupTitle {
			return strings.ToLower(out[i].GroupTitle) < strings.ToLower(out[j].GroupTitle)
		}
		if out[i].Date != out[j].Date {
			return out[i].Date > out[j].Date
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (s *Store) hubTags(rows []HubRow) error {
	if len(rows) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(rows))
	at := map[int64]int{}
	for i, r := range rows {
		ids = append(ids, r.ID)
		at[r.ID] = i
	}
	r, err := s.Query(`SELECT item, name FROM tags WHERE item IN (` + joinIDs(ids) + `) ORDER BY name`)
	if err != nil {
		return err
	}
	for r.Next() {
		if i, ok := at[r.Int("item")]; ok {
			rows[i].Tags = append(rows[i].Tags, r.Str("name"))
		}
	}
	return nil
}

func filterHubRows(rows []HubRow, f HubFilter) []HubRow {
	out := rows[:0]
	color := strings.ToLower(strings.TrimSpace(f.Color))
	tag := strings.TrimSpace(f.Tag)
	q := strings.ToLower(strings.TrimSpace(f.Query))
	since := strings.TrimSpace(f.Since)
	for _, r := range rows {
		if f.Item != 0 && r.GroupID != f.Item {
			continue
		}
		switch f.Kind {
		case "":
		case "note":
			if r.Kind != "note" && !(r.Kind == "annotation" && r.Type == 2) {
				continue
			}
		case "annotation":
			if r.Kind != "annotation" {
				continue
			}
		default:
			if r.Kind != "annotation" || annotationKindName(r.Type) != f.Kind {
				continue
			}
		}
		if color != "" && strings.ToLower(r.Color) != color {
			continue
		}
		if tag != "" && !containsTag(r.Tags, tag) {
			continue
		}
		if q != "" && !hubMatches(r, q) {
			continue
		}
		if since != "" && r.Date < since {
			continue
		}
		out = append(out, r)
	}
	return out
}

func containsTag(tags []string, tag string) bool {
	for _, t := range tags {
		if t == tag {
			return true
		}
	}
	return false
}

func hubMatches(r HubRow, q string) bool {
	for _, field := range []string{r.Title, r.Text, r.Comment, r.GroupTitle} {
		if strings.Contains(strings.ToLower(field), q) {
			return true
		}
	}
	return false
}
