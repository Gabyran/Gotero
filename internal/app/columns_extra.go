package app

import (
	"strconv"
	"strings"

	"gotero/internal/store"
)

func columnByID(id string) (libColumn, bool) {
	for _, c := range libColumnDefs {
		if c.ID == id {
			return c, true
		}
	}
	return libColumn{}, false
}

func (a *App) columnByID(id string) (libColumn, bool) {
	for _, c := range a.columnDefs() {
		if c.ID == id {
			return c, true
		}
	}
	return libColumn{}, false
}

func columnSortable(c libColumn) bool {
	if c.Kind == "plugin" {
		return true
	}
	if !c.Sortable {
		return false
	}
	switch c.Kind {
	case "title", "creators", "field", "fielddate", "year", "collections", jrankKindRank, jrankKindIF, jrankKindCAS, jrankKindJCR, progressKind, heatTimeKind,
		citedKind, essTagTextKind, essStatusKind, essRatingKind, essRemarkKind:
		return true
	}
	return false
}

func (a *App) sortValue(c libColumn, r store.Row) string {
	switch c.Kind {
	case "title":
		return r.Title
	case "creators":
		if r.Creators != "" {
			return r.Creators
		}
		return a.who[r.ID]
	case "field", "fielddate":
		return a.columnFieldValue(r, c.Field)
	case "year":
		return rowYear(r.Date)
	case "collections":
		return strings.Join(a.columnExtra(r.ID).Collections, ", ")
	case jrankKindRank, jrankKindIF, jrankKindCAS, jrankKindJCR:
		return a.jrankSortValue(r, c.Kind)
	case progressKind:
		return a.progressSortValue(r.ID)
	case heatTimeKind:
		return a.heatSortValue(r.ID)
	case citedKind:
		return a.citedSortValue(r)
	case essTagTextKind:
		return strings.Join(essTagTexts(a.columnExtra(r.ID).Tags), " ")
	case essStatusKind:
		return a.statusSortLabel(r.ID)
	case essRatingKind:
		if n := a.ratingOf(r.ID); n > 0 {
			return strconv.Itoa(n)
		}
	case essRemarkKind:
		return a.remarkOf(r.ID)
	}
	return ""
}

func rowYear(date string) string {
	head, _, _ := strings.Cut(strings.TrimSpace(date), " ")
	if len(head) < 4 {
		return ""
	}
	y := head[:4]
	for i := 0; i < 4; i++ {
		if y[i] < '0' || y[i] > '9' {
			return ""
		}
	}
	if y == "0000" {
		return ""
	}
	return y
}

func (a *App) columnFieldName(col int) string {
	if col < 0 || col >= len(a.tblCols) {
		return ""
	}
	return a.tblCols[col].Field
}

func (a *App) columnFieldValue(r store.Row, field string) string {
	return store.ResolveColumnField(r.Type, field, a.columnExtra(r.ID).Fields)
}
