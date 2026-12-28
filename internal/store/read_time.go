package store

import (
	"sort"
	"time"
)

const (
	ReadTimeKindPDF     = "pdf"
	ReadTimeKindChapter = "chapter"
	ReadTimeKindSegment = "segment"

	ReadTimeDayFormat = "2006-01-02"
)

type ReadTimeWrite struct {
	Item  int64
	Kind  string
	Unit  int
	Total int
	Day   string
	Secs  int
}

type ReadTimeUnit struct {
	Kind string
	Unit int
	Secs int
}

type ReadTimeDetail struct {
	Item    int64
	Parent  int64
	Kind    string
	Total   int
	Secs    int
	Top     int
	TopSecs int
	Units   []ReadTimeUnit
	Updated int64
}

type ReadTimeHeat struct {
	Item    int64
	Parent  int64
	Kind    string
	Secs    int
	Total   int
	Span    int
	Peak    int
	Units   int
	Buckets []int
}

func (s *Store) AddReadTime(w ReadTimeWrite) error {
	if w.Item == 0 || w.Secs <= 0 {
		return nil
	}
	day := w.Day
	if day == "" {
		day = time.Now().Format(ReadTimeDayFormat)
	}
	unit := w.Unit
	if unit < 1 {
		unit = 1
	}
	return s.Exec(`INSERT INTO read_time(item, kind, unit, total, day, secs, updated) VALUES(?,?,?,?,?,?,?)
		ON CONFLICT(item, kind, unit, day) DO UPDATE SET
			secs=read_time.secs+excluded.secs,
			total=CASE WHEN excluded.total>0 THEN excluded.total ELSE read_time.total END,
			updated=excluded.updated`, w.Item, w.Kind, unit, w.Total, day, w.Secs, time.Now().Unix())
}

func (s *Store) ReadTimeTotal() (int, int) {
	r, err := s.Query(`SELECT count(DISTINCT item) AS items, coalesce(sum(secs),0) AS secs FROM read_time`)
	if err != nil || !r.Next() {
		return 0, 0
	}
	return int(r.Int("items")), int(r.Int("secs"))
}

func (s *Store) ReadTimeDetail(item int64) (ReadTimeDetail, bool) {
	return s.ReadTimeDetailMany([]int64{item})
}

func (s *Store) ReadTimeDetailMany(ids []int64) (ReadTimeDetail, bool) {
	d := ReadTimeDetail{}
	units := map[[2]any]int{}
	found := false
	err := progressChunks(ids, func(chunk []int64) error {
		marks := progressMarks(len(chunk))
		r, err := s.Query(`SELECT r.item AS item, i.parent AS parent, r.kind AS kind, r.unit AS unit,
				MAX(r.total) AS total, SUM(r.secs) AS secs, MAX(r.updated) AS updated
			FROM read_time r JOIN items i ON i.id=r.item
			WHERE r.item IN (`+marks+`) GROUP BY r.kind, r.unit`, progressArgs(chunk)...)
		if err != nil {
			return err
		}
		for r.Next() {
			found = true
			id := r.Int("item")
			if d.Item == 0 || id < d.Item {
				d.Item = id
			}
			if parent := r.Int("parent"); d.Parent == 0 || parent < d.Parent {
				d.Parent = parent
			}
			if updated := r.Int("updated"); updated > d.Updated {
				d.Updated = updated
			}
			if total := int(r.Int("total")); total > d.Total {
				d.Total = total
			}
			units[[2]any{r.Str("kind"), int(r.Int("unit"))}] += int(r.Int("secs"))
		}
		return nil
	})
	if err != nil || !found {
		return ReadTimeDetail{}, false
	}
	perKind := map[string]int{}
	for k, secs := range units {
		kind := k[0].(string)
		unit := k[1].(int)
		d.Units = append(d.Units, ReadTimeUnit{Kind: kind, Unit: unit, Secs: secs})
		perKind[kind] += secs
		d.Secs += secs
	}
	for kind, secs := range perKind {
		if secs > perKind[d.Kind] || d.Kind == "" {
			d.Kind = kind
		}
	}
	sortUnits(d.Units)
	for _, u := range d.Units {
		if u.Kind != d.Kind {
			continue
		}
		if u.Secs > d.TopSecs || d.Top == 0 {
			d.Top, d.TopSecs = u.Unit, u.Secs
		}
	}
	return d, true
}

func sortUnits(units []ReadTimeUnit) {
	sort.Slice(units, func(i, j int) bool {
		if units[i].Kind != units[j].Kind {
			return units[i].Kind < units[j].Kind
		}
		return units[i].Unit < units[j].Unit
	})
}

func (s *Store) ReadTimeBatch(ids []int64, buckets int) ([]ReadTimeHeat, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if buckets < 1 {
		buckets = 1
	}
	type kindKey struct {
		item int64
		kind string
	}
	perKind := map[kindKey]*ReadTimeHeat{}
	best := map[int64]*ReadTimeHeat{}
	var order []int64
	if len(ids) > readProgressChunk {
		r, err := s.Query(`SELECT r.item AS item, i.parent AS parent, r.kind AS kind, SUM(r.secs) AS secs,
				COUNT(DISTINCT r.unit) AS units, MAX(r.total) AS total, MAX(r.unit) AS max_unit
			FROM read_time r JOIN items i ON i.id=r.item
			GROUP BY r.item, r.kind`)
		if err != nil {
			return nil, err
		}
		if r.Len() == 0 {
			return nil, nil
		}
		want := make(map[int64]bool, len(ids))
		for _, id := range ids {
			want[id] = true
		}
		for r.Next() {
			item := r.Int("item")
			if !want[item] {
				continue
			}
			total := int(r.Int("total"))
			maxUnit := int(r.Int("max_unit"))
			span := total
			if maxUnit > span {
				span = maxUnit
			}
			if span < 1 {
				span = 1
			}
			nb := span
			if nb > buckets {
				nb = buckets
			}
			h := &ReadTimeHeat{
				Item:    item,
				Parent:  r.Int("parent"),
				Kind:    r.Str("kind"),
				Secs:    int(r.Int("secs")),
				Units:   int(r.Int("units")),
				Total:   total,
				Span:    span,
				Buckets: make([]int, nb),
			}
			perKind[kindKey{item, h.Kind}] = h
			if cur, ok := best[item]; !ok {
				order = append(order, item)
				best[item] = h
			} else if h.Secs > cur.Secs {
				best[item] = h
			}
		}
		if len(order) == 0 {
			return nil, nil
		}
		ur, err := s.Query(`SELECT item, kind, unit, SUM(secs) AS secs FROM read_time GROUP BY item, kind, unit`)
		if err != nil {
			return nil, err
		}
		for ur.Next() {
			h := perKind[kindKey{ur.Int("item"), ur.Str("kind")}]
			if h == nil || len(h.Buckets) == 0 {
				continue
			}
			secs := int(ur.Int("secs"))
			if secs <= 0 {
				continue
			}
			if secs > h.Peak {
				h.Peak = secs
			}
			unit := int(ur.Int("unit"))
			b := (unit - 1) * len(h.Buckets) / h.Span
			if b < 0 {
				b = 0
			}
			if b >= len(h.Buckets) {
				b = len(h.Buckets) - 1
			}
			if secs > h.Buckets[b] {
				h.Buckets[b] = secs
			}
		}
		out := make([]ReadTimeHeat, 0, len(order))
		for _, id := range order {
			out = append(out, *best[id])
		}
		return out, nil
	}
	err := progressChunks(ids, func(chunk []int64) error {
		marks := progressMarks(len(chunk))
		args := progressArgs(chunk)
		r, err := s.Query(`SELECT r.item AS item, i.parent AS parent, r.kind AS kind, SUM(r.secs) AS secs,
				COUNT(DISTINCT r.unit) AS units, MAX(r.total) AS total, MAX(r.unit) AS max_unit
			FROM read_time r JOIN items i ON i.id=r.item
			WHERE r.item IN (`+marks+`) GROUP BY r.item, r.kind`, args...)
		if err != nil {
			return err
		}
		for r.Next() {
			item := r.Int("item")
			total := int(r.Int("total"))
			maxUnit := int(r.Int("max_unit"))
			span := total
			if maxUnit > span {
				span = maxUnit
			}
			if span < 1 {
				span = 1
			}
			nb := span
			if nb > buckets {
				nb = buckets
			}
			h := &ReadTimeHeat{
				Item:    item,
				Parent:  r.Int("parent"),
				Kind:    r.Str("kind"),
				Secs:    int(r.Int("secs")),
				Units:   int(r.Int("units")),
				Total:   total,
				Span:    span,
				Buckets: make([]int, nb),
			}
			perKind[kindKey{item, h.Kind}] = h
			if cur, ok := best[item]; !ok {
				order = append(order, item)
				best[item] = h
			} else if h.Secs > cur.Secs {
				best[item] = h
			}
		}
		ur, err := s.Query(`SELECT item, kind, unit, SUM(secs) AS secs
			FROM read_time
			WHERE item IN (`+marks+`)
			GROUP BY item, kind, unit`, args...)
		if err != nil {
			return err
		}
		for ur.Next() {
			h := perKind[kindKey{ur.Int("item"), ur.Str("kind")}]
			if h == nil || len(h.Buckets) == 0 {
				continue
			}
			secs := int(ur.Int("secs"))
			if secs <= 0 {
				continue
			}
			if secs > h.Peak {
				h.Peak = secs
			}
			unit := int(ur.Int("unit"))
			b := (unit - 1) * len(h.Buckets) / h.Span
			if b < 0 {
				b = 0
			}
			if b >= len(h.Buckets) {
				b = len(h.Buckets) - 1
			}
			if secs > h.Buckets[b] {
				h.Buckets[b] = secs
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	out := make([]ReadTimeHeat, 0, len(order))
	for _, id := range order {
		out = append(out, *best[id])
	}
	return out, nil
}

func (s *Store) ClearReadTime(ids []int64) (int, error) {
	n := 0
	err := progressChunks(ids, func(chunk []int64) error {
		marks := progressMarks(len(chunk))
		args := append(progressArgs(chunk), progressArgs(chunk)...)
		r, err := s.Query(`SELECT count(*) AS n FROM read_time WHERE item IN (`+marks+`)
			OR item IN (SELECT id FROM items WHERE parent IN (`+marks+`))`, args...)
		if err != nil {
			return err
		}
		if r.Next() {
			n += int(r.Int("n"))
		}
		return s.Exec(`DELETE FROM read_time WHERE item IN (`+marks+`)
			OR item IN (SELECT id FROM items WHERE parent IN (`+marks+`))`, args...)
	})
	return n, err
}

func (s *Store) ClearAllReadTime() (int, error) {
	n, _ := s.ReadTimeTotal()
	return n, s.Exec(`DELETE FROM read_time`)
}
