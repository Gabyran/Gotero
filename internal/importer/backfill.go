package importer

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"time"

	"gotero/internal/pdfapi"
	"gotero/internal/store"
)

type TextSource func(ctx context.Context, key string, data []byte) (string, int, error)

type TypeStats struct {
	Filled  int
	NoText  int
	Failed  int
	Missing int
	Chars   int
	Pages   int
}

type BackfillResult struct {
	Candidates int
	Filled     int
	NoText     int
	Failed     int
	Missing    int
	Chars      int
	Pages      int
	Duration   time.Duration
	ByType     map[string]*TypeStats
}

func (r *BackfillResult) stat(kind string) *TypeStats {
	if r.ByType == nil {
		r.ByType = map[string]*TypeStats{}
	}
	s := r.ByType[kind]
	if s == nil {
		s = &TypeStats{}
		r.ByType[kind] = s
	}
	return s
}

type BackfillOptions struct {
	Limit    int
	Apply    bool
	Progress func(done, total int)
}

type backfillTarget struct {
	item        int64
	key         string
	contentType string
	path        string
}

func (t backfillTarget) kind() FileKind {
	return FileKindOf(t.contentType, t.path)
}

func FullTextCandidates(st *store.Store, limit int) (int, error) {
	targets, err := backfillTargets(st, limit)
	if err != nil {
		return 0, err
	}
	return len(targets), nil
}

func backfillTargets(st *store.Store, limit int) ([]backfillTarget, error) {
	q := `SELECT i.id AS item, i.key AS key, a.content_type AS ct, a.path AS path
		FROM items i JOIN attachments a ON a.item=i.id
		WHERE i.deleted=0 AND (
			a.content_type IN ('application/pdf','application/caj','application/epub+zip','text/html','application/xhtml+xml','text/plain','text/markdown','application/vnd.openxmlformats-officedocument.wordprocessingml.document','application/msword')
			OR a.path LIKE '%.pdf' OR a.path LIKE '%.caj' OR a.path LIKE '%.nh' OR a.path LIKE '%.kdh'
			OR a.path LIKE '%.epub' OR a.path LIKE '%.html' OR a.path LIKE '%.htm'
			OR a.path LIKE '%.xhtml' OR a.path LIKE '%.txt' OR a.path LIKE '%.md'
			OR a.path LIKE '%.docx' OR a.path LIKE '%.doc')
		AND NOT EXISTS (SELECT 1 FROM fulltext_doc f WHERE f.item=i.id AND f.text<>'')
		ORDER BY i.id`
	if limit > 0 {
		q += " LIMIT " + itoa(limit)
	}
	r, err := st.Query(q)
	if err != nil {
		return nil, err
	}
	out := make([]backfillTarget, 0, r.Len())
	for r.Next() {
		t := backfillTarget{item: r.Int("item"), key: r.Str("key"), contentType: r.Str("ct"), path: r.Str("path")}
		if t.kind() == KindUnknown {
			continue
		}
		out = append(out, t)
	}
	return out, nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func BackfillFullText(ctx context.Context, st *store.Store, src TextSource, limit int, apply bool) (*BackfillResult, error) {
	var fileSrc FileTextSource
	if src != nil {
		fileSrc = func(ctx context.Context, req TextRequest) (string, int, error) {
			return src(ctx, req.Key, req.Data)
		}
	}
	return BackfillText(ctx, st, fileSrc, BackfillOptions{Limit: limit, Apply: apply})
}

func BackfillText(ctx context.Context, st *store.Store, src FileTextSource, opts BackfillOptions) (*BackfillResult, error) {
	start := time.Now()
	res := &BackfillResult{}
	targets, err := backfillTargets(st, opts.Limit)
	if err != nil {
		return nil, err
	}
	res.Candidates = len(targets)
	if src == nil {
		res.Duration = time.Since(start)
		return res, nil
	}
	total := len(targets)
	for i, t := range targets {
		if err := ctx.Err(); err != nil {
			res.Duration = time.Since(start)
			return res, err
		}
		kind := t.kind()
		stats := res.stat(kind.String())
		text, pages, outcome := extractTarget(ctx, st, t, src)
		switch outcome {
		case outcomeMissing:
			res.Missing++
			stats.Missing++
		case outcomeNoText:
			res.NoText++
			stats.NoText++
		case outcomeFailed:
			res.Failed++
			stats.Failed++
		case outcomeFilled:
			res.Pages += pages
			res.Chars += len([]rune(text))
			stats.Pages += pages
			stats.Chars += len([]rune(text))
			if opts.Apply {
				if err := st.SetItemFullText(t.item, text); err != nil {
					res.Failed++
					stats.Failed++
					break
				}
			}
			res.Filled++
			stats.Filled++
		}
		if opts.Progress != nil {
			opts.Progress(i+1, total)
		}
	}
	res.Duration = time.Since(start)
	return res, nil
}

func ExtractAttachment(ctx context.Context, st *store.Store, item int64, src FileTextSource) error {
	if src == nil {
		return nil
	}
	r, err := st.Query(`SELECT i.key AS key, a.content_type AS ct, a.path AS path
		FROM items i JOIN attachments a ON a.item=i.id WHERE i.id=? AND i.deleted=0`, item)
	if err != nil {
		return err
	}
	if !r.Next() {
		return nil
	}
	t := backfillTarget{item: item, key: r.Str("key"), contentType: r.Str("ct"), path: r.Str("path")}
	if t.kind() == KindUnknown {
		return nil
	}
	if ok, err := st.HasFullText(item); err != nil || ok {
		return err
	}
	text, _, outcome := extractTarget(ctx, st, t, src)
	if outcome != outcomeFilled {
		return nil
	}
	return st.SetItemFullText(item, text)
}

type extractOutcome int

const (
	outcomeFilled extractOutcome = iota
	outcomeNoText
	outcomeMissing
	outcomeFailed
)

func extractTarget(ctx context.Context, st *store.Store, t backfillTarget, src FileTextSource) (string, int, extractOutcome) {
	rc, err := st.OpenAttachment(ctx, t.key)
	if err != nil {
		return "", 0, outcomeMissing
	}
	data, err := io.ReadAll(rc)
	rc.Close()
	if err != nil {
		return "", 0, outcomeMissing
	}
	text, pages, err := src(ctx, TextRequest{Key: t.key, ContentType: t.contentType, Filename: t.path, Data: data})
	if err != nil {
		if errors.Is(err, ErrNoText) {
			return "", 0, outcomeNoText
		}
		if ctx.Err() != nil {
			return "", 0, outcomeFailed
		}
		return "", 0, outcomeFailed
	}
	text = normalizeText(text)
	if strings.TrimSpace(text) == "" {
		return "", 0, outcomeNoText
	}
	return text, pages, outcomeFilled
}

func EngineTextSource(engine pdfapi.Engine) TextSource {
	if engine == nil {
		return nil
	}
	return func(ctx context.Context, key string, data []byte) (string, int, error) {
		doc, err := engine.Open(ctx, bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return "", 0, err
		}
		defer doc.Close()
		text, pages, err := pdfapi.ExtractText(ctx, doc)
		if err != nil {
			return "", pages, err
		}
		return text, doc.PageCount(), nil
	}
}
