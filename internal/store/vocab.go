package store

import (
	"fmt"
	"strings"
	"time"

	"gotero/internal/vocab"
)

type VocabFilter struct {
	Query   string
	Item    int64
	Mastery int
	DueOnly bool
	Now     time.Time
}

type VocabItem struct {
	ID    int64
	Title string
	Count int
}

func (s *Store) nextRowID(table string) (int64, error) {
	r, err := s.Query(`SELECT ifnull(max(id),0)+1 AS id FROM ` + table)
	if err != nil {
		return 0, err
	}
	if !r.Next() {
		return 1, nil
	}
	return r.Int("id"), nil
}

func (s *Store) AddVocab(e vocab.Entry) (int64, error) {
	id, err := s.nextRowID("vocab")
	if err != nil {
		return 0, err
	}
	if e.Added == "" {
		e.Added = vocab.Stamp(time.Now())
	}
	if e.Due == "" {
		e.Due = vocab.Today(time.Now())
	}
	if e.Mastery < vocab.MasteryNew || e.Mastery > vocab.MasteryKnown {
		e.Mastery = vocab.MasteryNew
	}
	if e.Mastery == vocab.MasteryNew {
		e.Step = -1
		e.Reviewed = ""
	}
	err = s.Exec(`INSERT INTO vocab(id, term, lemma, context, translation, item, attachment, pos, pos_label, lang, added, mastery, step, due, reviewed)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		id, strings.TrimSpace(e.Term), strings.TrimSpace(e.Lemma), strings.TrimSpace(e.Context),
		strings.TrimSpace(e.Translation), e.Item, e.AttachmentKey, e.Pos, e.PosLabel, e.Lang,
		e.Added, e.Mastery, e.Step, e.Due, e.Reviewed)
	if err != nil {
		return 0, err
	}
	return id, nil
}

func (s *Store) VocabHas(term, attachment string) (bool, error) {
	term = strings.TrimSpace(term)
	r, err := s.Query(`SELECT term FROM vocab WHERE attachment=?`, attachment)
	if err != nil {
		return false, err
	}
	for r.Next() {
		if strings.EqualFold(strings.TrimSpace(r.Str("term")), term) {
			return true, nil
		}
	}
	return false, nil
}

func (s *Store) VocabList(f VocabFilter) ([]vocab.Entry, error) {
	var where []string
	var args []any
	if f.Item > 0 {
		where = append(where, `v.item=?`)
		args = append(args, f.Item)
	}
	if f.Mastery >= 0 {
		where = append(where, `v.mastery=?`)
		args = append(args, f.Mastery)
	}
	if f.DueOnly {
		now := f.Now
		if now.IsZero() {
			now = time.Now()
		}
		where = append(where, `(v.due='' OR v.due<=?)`)
		args = append(args, vocab.Today(now))
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		like := "%" + vocabEscapeLike(q) + "%"
		where = append(where, `(v.term LIKE ? ESCAPE '\' OR v.context LIKE ? ESCAPE '\' OR v.translation LIKE ? ESCAPE '\' OR v.lemma LIKE ? ESCAPE '\')`)
		args = append(args, like, like, like, like)
	}
	q := `SELECT v.id, v.term, v.lemma, v.context, v.translation, v.item, ifnull(i.title,'') AS item_title,
		v.attachment, v.pos, v.pos_label, v.lang, v.added, v.mastery, v.step, v.due, v.reviewed
		FROM vocab v LEFT JOIN items i ON i.id=v.item`
	if len(where) > 0 {
		q += ` WHERE ` + strings.Join(where, ` AND `)
	}
	q += ` ORDER BY v.added DESC, v.id DESC`
	r, err := s.Query(q, args...)
	if err != nil {
		return nil, err
	}
	var out []vocab.Entry
	for r.Next() {
		out = append(out, vocab.Entry{
			ID:            r.Int("id"),
			Term:          r.Str("term"),
			Lemma:         r.Str("lemma"),
			Context:       r.Str("context"),
			Translation:   r.Str("translation"),
			Item:          r.Int("item"),
			ItemTitle:     r.Str("item_title"),
			AttachmentKey: r.Str("attachment"),
			Pos:           r.Str("pos"),
			PosLabel:      r.Str("pos_label"),
			Lang:          r.Str("lang"),
			Added:         r.Str("added"),
			Mastery:       int(r.Int("mastery")),
			Step:          int(r.Int("step")),
			Due:           r.Str("due"),
			Reviewed:      r.Str("reviewed"),
		})
	}
	return out, nil
}

func (s *Store) VocabGet(id int64) (vocab.Entry, error) {
	list, err := s.VocabList(VocabFilter{Mastery: -1})
	if err != nil {
		return vocab.Entry{}, err
	}
	for _, e := range list {
		if e.ID == id {
			return e, nil
		}
	}
	return vocab.Entry{}, fmt.Errorf("store: 生词 %d 不存在", id)
}

func (s *Store) VocabUpdate(e vocab.Entry) error {
	return s.Exec(`UPDATE vocab SET term=?, lemma=?, context=?, translation=?, mastery=?, step=?, due=? WHERE id=?`,
		strings.TrimSpace(e.Term), strings.TrimSpace(e.Lemma), strings.TrimSpace(e.Context),
		strings.TrimSpace(e.Translation), e.Mastery, e.Step, e.Due, e.ID)
}

func (s *Store) VocabSetTranslation(id int64, text string) error {
	return s.Exec(`UPDATE vocab SET translation=? WHERE id=?`, strings.TrimSpace(text), id)
}

func (s *Store) VocabDelete(ids []int64) error {
	for _, id := range ids {
		if err := s.Exec(`DELETE FROM vocab WHERE id=?`, id); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) VocabSetMastery(ids []int64, mastery int, now time.Time) error {
	if mastery < vocab.MasteryNew || mastery > vocab.MasteryKnown {
		return fmt.Errorf("store: 掌握程度 %d 不认识", mastery)
	}
	for _, id := range ids {
		if mastery == vocab.MasteryNew {
			if err := s.Exec(`UPDATE vocab SET mastery=?, step=-1, due=?, reviewed='' WHERE id=?`,
				mastery, vocab.Today(now), id); err != nil {
				return err
			}
			continue
		}
		if err := s.Exec(`UPDATE vocab SET mastery=?, due=CASE WHEN due='' THEN ? ELSE due END WHERE id=?`,
			mastery, vocab.Today(now), id); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) VocabReview(id int64, known bool, now time.Time) (vocab.Entry, error) {
	e, err := s.VocabGet(id)
	if err != nil {
		return vocab.Entry{}, err
	}
	step, mastery, due := vocab.Schedule(e.Step, known, now)
	if err := s.Exec(`UPDATE vocab SET step=?, mastery=?, due=?, reviewed=? WHERE id=?`,
		step, mastery, due, vocab.Stamp(now), id); err != nil {
		return vocab.Entry{}, err
	}
	e.Step, e.Mastery, e.Due, e.Reviewed = step, mastery, due, vocab.Stamp(now)
	return e, nil
}

func (s *Store) VocabItems() ([]VocabItem, error) {
	r, err := s.Query(`SELECT v.item AS id, ifnull(i.title,'') AS title, count(*) AS n
		FROM vocab v LEFT JOIN items i ON i.id=v.item WHERE v.item>0
		GROUP BY v.item ORDER BY title`)
	if err != nil {
		return nil, err
	}
	var out []VocabItem
	for r.Next() {
		out = append(out, VocabItem{ID: r.Int("id"), Title: r.Str("title"), Count: int(r.Int("n"))})
	}
	return out, nil
}

func vocabEscapeLike(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}
