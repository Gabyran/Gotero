package app

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"golang.org/x/net/html"
	"gotero/internal/aichat"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/store"
)

const paneAIChat = "ai"

var aiStarterQuestions = []string{"这篇主要解决什么问题？", "方法里最关键的一步是什么？", "结论有哪些局限？"}

type aiPane struct {
	mu sync.Mutex

	loaded bool
	item   int64
	convs  []store.AIConversation
	conv   int64
	msgs   []store.AIMessage

	input    string
	noAnn    bool
	noSel    string
	menuOpen bool
	pickOpen bool
	pickQ    string
	pickRail string
	scroll   ui.ScrollState
	follow   bool

	busy    bool
	reading bool
	partial string
	model   string
	cancel  context.CancelFunc
	seq     int
	started time.Time
	settled *aiSettle
	err     error
	errHost string
	took    map[int64]time.Duration

	pages    []aichat.Page
	pagesGen uint64

	mdSrc  map[string]*html.Node
	status string
}

type aiSettle struct {
	seq        int
	conv       int64
	replace    int64
	text       string
	model      string
	err        error
	stopped    bool
	took       time.Duration
	pages      []aichat.Page
	pagesGen   uint64
	cachePages bool
}

func (r *nativeReader) aiInvalidatePages() {
	if r.ai == nil {
		return
	}
	k := r.ai
	k.mu.Lock()
	k.pagesGen++
	k.pages = nil
	k.mu.Unlock()
}

func (r *nativeReader) aiState() *aiPane {
	if r.ai == nil {
		r.ai = &aiPane{follow: true, took: map[int64]time.Duration{}, mdSrc: map[string]*html.Node{}}
	}
	return r.ai
}

func (k *aiPane) markdown(src string) *html.Node {
	if n, ok := k.mdSrc[src]; ok {
		return n
	}
	if len(k.mdSrc) > 64 {
		k.mdSrc = map[string]*html.Node{}
	}
	n := parseAIMarkdown(src)
	k.mdSrc[src] = n
	return n
}

func (r *nativeReader) aiProviders() []aichat.Provider {
	if r.opts.NoteDB == nil {
		return nil
	}
	return aichat.ParseProviders(r.opts.NoteDB.Pref(aichat.PrefProviders, ""))
}

func (r *nativeReader) aiResolve() (aichat.Provider, string, bool) {
	ps := r.aiProviders()
	sel := ""
	if r.opts.NoteDB != nil {
		sel = r.opts.NoteDB.Pref(aichat.PrefDefault, "")
	}
	return aichat.Resolve(ps, sel)
}

func (r *nativeReader) aiLoad() {
	k := r.aiState()
	if k.loaded || r.opts.NoteDB == nil {
		return
	}
	k.loaded = true
	id, err := r.detailItem()
	if err != nil {
		k.status = err.Error()
		return
	}
	k.item = id
	k.convs, _ = r.opts.NoteDB.AIConversations(id)
	if len(k.convs) > 0 && k.conv == 0 {
		r.aiOpenConv(k.convs[0].ID)
	}
}

func (r *nativeReader) aiReloadConvs() {
	k := r.aiState()
	if r.opts.NoteDB == nil {
		return
	}
	k.convs, _ = r.opts.NoteDB.AIConversations(k.item)
}

func (r *nativeReader) aiOpenConv(id int64) {
	k := r.aiState()
	if k.busy {
		r.aiStop()
	}
	k.conv, k.err, k.partial = id, nil, ""
	k.msgs = nil
	if id != 0 && r.opts.NoteDB != nil {
		k.msgs, _ = r.opts.NoteDB.AIMessages(id)
	}
	k.follow = true
	k.scroll.Y = 1e9
}

func (r *nativeReader) aiNewConv() {
	r.aiOpenConv(0)
	k := r.aiState()
	k.input, k.noSel = "", ""
}

func (k *aiPane) title() string {
	for _, cv := range k.convs {
		if cv.ID == k.conv {
			if cv.Title != "" {
				return cv.Title
			}
			return tr("未命名对话")
		}
	}
	return tr("新对话")
}

func aiConvTitle(q string) string {
	q = strings.Join(strings.Fields(q), " ")
	if utf8.RuneCountInString(q) > 24 {
		return string([]rune(q)[:24]) + "…"
	}
	return q
}

func (r *nativeReader) aiSelection() (text, label string) {
	s := strings.Join(strings.Fields(r.sel.Text), " ")
	if s == "" {
		return "", ""
	}
	p := r.sel.From.Page
	if p >= 0 && p < len(r.labels) {
		label = r.labels[p]
	}
	return s, label
}

func aiQuote(text, label string) string {
	if text == "" {
		return ""
	}
	if label == "" {
		return text
	}
	return "[p." + label + "] " + text
}

func aiSplitQuote(q string) (label, text string) {
	if strings.HasPrefix(q, "[p.") {
		if i := strings.Index(q, "] "); i > 3 {
			return q[3:i], q[i+2:]
		}
	}
	return "", q
}

func (r *nativeReader) aiAnnotations() []aichat.Annotation {
	var out []aichat.Annotation
	for _, a := range r.annots {
		if strings.TrimSpace(a.Text) == "" && strings.TrimSpace(a.Comment) == "" {
			continue
		}
		out = append(out, aichat.Annotation{Page: a.PageLabel, Text: a.Text, Comment: a.Comment})
	}
	return out
}

func (r *nativeReader) aiPaper() aichat.Paper {
	var p aichat.Paper
	if d, err := r.itemDetail(); err == nil && d != nil {
		p.Title = d.Title
		p.Authors = creatorSummary(d.Creators)
		if y := displayDate(d.Date); len(y) >= 4 {
			p.Year = y[:4]
		}
		p.Publication = fieldValue(d.Fields, "publicationTitle")
		p.Abstract = fieldValue(d.Fields, "abstractNote")
	}
	if !r.aiState().noAnn {
		p.Annotations = r.aiAnnotations()
	}
	return p
}

func (r *nativeReader) aiHistory(upTo int) []aichat.Turn {
	k := r.aiState()
	var out []aichat.Turn
	for i, m := range k.msgs {
		if upTo >= 0 && i > upTo {
			break
		}
		text := m.Text
		if m.Role == "assistant" {
			text, _ = aichat.SplitFollowUps(text)
		}
		_, q := aiSplitQuote(m.Quote)
		label, _ := aiSplitQuote(m.Quote)
		if label != "" {
			q = "（第 " + label + " 页）" + q
		}
		out = append(out, aichat.Turn{Role: m.Role, Text: text, Quote: q})
	}
	return out
}

func (r *nativeReader) aiAsk(question string) {
	k := r.aiState()
	question = strings.TrimSpace(question)
	if question == "" || k.busy || r.opts.NoteDB == nil {
		return
	}
	k.err = nil
	if _, _, ok := r.aiResolve(); !ok {
		k.err = &aichat.Error{Kind: aichat.ErrConfig}
		return
	}
	db := r.opts.NoteDB
	quote := ""
	if sel, label := r.aiSelection(); sel != "" && k.noSel != sel {
		quote = aiQuote(sel, label)
	}
	if k.conv == 0 {
		id, err := db.NewAIConversation(k.item, aiConvTitle(question))
		if err != nil {
			k.status = err.Error()
			return
		}
		k.conv = id
	}
	if _, err := db.AddAIMessage(store.AIMessage{Conv: k.conv, Role: "user", Text: question, Quote: quote}); err != nil {
		k.status = err.Error()
		return
	}
	k.input = ""
	k.msgs, _ = db.AIMessages(k.conv)
	r.aiReloadConvs()
	r.aiGenerate(len(k.msgs)-1, 0)
}

func (r *nativeReader) aiRetry() {
	k := r.aiState()
	if k.busy || len(k.msgs) == 0 {
		return
	}
	k.err = nil
	last := len(k.msgs) - 1
	replace := int64(0)
	if k.msgs[last].Role == "assistant" {
		replace = k.msgs[last].ID
		last--
	}
	if last < 0 || k.msgs[last].Role != "user" {
		return
	}
	r.aiGenerate(last, replace)
}

func (r *nativeReader) aiGenerate(upTo int, replace int64) {
	k := r.aiState()
	prov, model, ok := r.aiResolve()
	if !ok {
		k.err = &aichat.Error{Kind: aichat.ErrConfig}
		return
	}
	paper := r.aiPaper()
	history := r.aiHistory(upTo)
	tl, n, labels := r.tl, r.pages, append([]string(nil), r.labels...)
	ctx, cancel := context.WithCancel(context.Background())
	k.mu.Lock()
	k.seq++
	seq, conv := k.seq, k.conv
	pages, pagesGen := k.pages, k.pagesGen
	k.busy, k.reading, k.partial, k.model, k.cancel = true, pages == nil, "", model, cancel
	k.started = time.Now()
	k.errHost = aiHost(prov.BaseURL)
	k.mu.Unlock()
	k.follow = true
	wake := r.opts.Wake
	go func() {
		cachePages := false
		if pages == nil && tl != nil {
			pages, cachePages = aiReadPages(ctx, tl, n, labels)
		}
		paper.Pages = pages
		k.mu.Lock()
		k.reading = false
		k.mu.Unlock()
		if wake != nil {
			wake()
		}
		msgs := aichat.BuildMessages(paper, history, 0)
		text, err := aichat.Stream(ctx, nil, prov, model, msgs, func(d string) {
			k.mu.Lock()
			if k.seq == seq {
				k.partial += d
			}
			k.mu.Unlock()
			if wake != nil {
				wake()
			}
		})
		stopped := errors.Is(err, context.Canceled)
		k.mu.Lock()
		if stopped {
			text = k.partial
		}
		k.settled = &aiSettle{
			seq:        seq,
			conv:       conv,
			replace:    replace,
			text:       text,
			model:      model,
			err:        err,
			stopped:    stopped,
			took:       time.Since(k.started),
			pages:      pages,
			pagesGen:   pagesGen,
			cachePages: cachePages,
		}
		k.mu.Unlock()
		if wake != nil {
			wake()
		}
	}()
}

func aiReadPages(ctx context.Context, tl *nreader.TextLayer, n int, labels []string) ([]aichat.Page, bool) {
	out := make([]aichat.Page, 0, n)
	complete := true
	for i := 0; i < n; i++ {
		if ctx.Err() != nil {
			return nil, false
		}
		s, err := tl.PageText(ctx, i)
		if err != nil {
			if errors.Is(err, pdfapi.ErrClosed) {
				return nil, false
			}
			complete = false
			continue
		}
		label := strconv.Itoa(i + 1)
		if i < len(labels) && strings.TrimSpace(labels[i]) != "" {
			label = strings.TrimSpace(labels[i])
		}
		out = append(out, aichat.Page{Label: label, Text: s})
	}
	return out, complete
}

func aiHost(base string) string {
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil || u.Host == "" {
		return tr("模型服务")
	}
	return u.Host
}

func (r *nativeReader) aiSettle() {
	k := r.aiState()
	k.mu.Lock()
	s := k.settled
	if s != nil && s.seq == k.seq {
		k.settled = nil
		k.busy, k.reading, k.cancel = false, false, nil
		if s.cachePages && s.pages != nil && s.pagesGen == k.pagesGen {
			k.pages = s.pages
		}
	} else {
		s = nil
	}
	k.mu.Unlock()
	if s == nil || r.opts.NoteDB == nil {
		return
	}
	db := r.opts.NoteDB
	if s.err != nil && !s.stopped {
		k.err = s.err
		k.partial = ""
		return
	}
	k.partial = ""
	if strings.TrimSpace(s.text) == "" {
		return
	}
	if s.replace != 0 {
		db.DeleteAIMessage(s.replace)
	}
	id, err := db.AddAIMessage(store.AIMessage{Conv: s.conv, Role: "assistant", Text: s.text, Model: s.model})
	if err == nil && !s.stopped {
		k.took[id] = s.took
	}
	if s.conv == k.conv {
		k.msgs, _ = db.AIMessages(k.conv)
	}
	r.aiReloadConvs()
}

func (r *nativeReader) aiStop() {
	k := r.aiState()
	k.mu.Lock()
	if k.cancel != nil {
		k.cancel()
	}
	k.mu.Unlock()
}

func (r *nativeReader) aiPageIndex(label string) (int, bool) {
	for i, l := range r.labels {
		if strings.TrimSpace(l) == label {
			return i, true
		}
	}
	if n, err := strconv.Atoi(label); err == nil && n >= 1 && n <= r.pages {
		return n - 1, true
	}
	return 0, false
}

func (r *nativeReader) aiJump(label string) {
	if i, ok := r.aiPageIndex(label); ok {
		r.jumpToRecorded(i)
	}
}

func (r *nativeReader) aiSaveAnnotation(m store.AIMessage, quote string) {
	k := r.aiState()
	body, _ := aichat.SplitFollowUps(m.Text)
	body = strings.TrimSpace(aiPageRef.ReplaceAllStringFunc(body, func(s string) string {
		if loc := aiPageRef.FindStringSubmatch(s); loc != nil {
			return "（p." + loc[1] + "）"
		}
		return s
	}))
	label, text := aiSplitQuote(quote)
	if text != "" && r.tl != nil {
		if page, ok := r.aiPageIndex(label); ok {
			hits, err := r.tl.Search(context.Background(), text, []int{page}, 1, nreader.SearchOptions{})
			if err == nil && len(hits) > 0 && len(hits[0].Rects) > 0 {
				prev := r.sel
				r.sel = nreader.Selection{From: nreader.Locator{Page: page, Offset: hits[0].Offset}, To: nreader.Locator{Page: page, Offset: hits[0].Offset + hits[0].Length}, Text: text, Rects: map[int][]pdfapi.Rect{page: hits[0].Rects}}
				ok := r.addAnnotationComment(nreader.TypeHighlight, body)
				r.sel = prev
				if ok {
					k.status = fmt.Sprintf(tr("已存成第 %s 页的批注"), label)
				}
				return
			}
		}
	}
	if !r.sel.Empty() {
		if r.addAnnotationComment(nreader.TypeHighlight, body) {
			k.status = tr("已存成选中原文的批注")
		}
		return
	}
	page := r.currentPage()
	r.addNoteAt(page, nreader.Point{X: 24, Y: 24})
	if r.active != "" {
		r.setComment(r.active, body)
		k.status = fmt.Sprintf(tr("已存成第 %s 页的便签"), r.labels[page])
	}
}

func aiHint(e *aichat.Error, host string) string {
	switch e.Kind {
	case aichat.ErrConfig:
		return tr("AI 问答用你自己的模型服务。填好接口地址和密钥，就能问这篇文献。")
	case aichat.ErrAuth:
		if e.Status > 0 {
			return trf("%s 拒绝了这个密钥（%d）。到设置里换一个再试，问题会留着。", host, e.Status)
		}
		return trf("%s 拒绝了这个密钥。到设置里换一个再试，问题会留着。", host)
	case aichat.ErrNetwork:
		return trf("%s 没有回应。看看网络或代理，好了点重试。", host)
	case aichat.ErrEmpty:
		return tr("这次没拿到回答，点重试再问一次，或者先换个模型。")
	}
	return tr("是服务那边的问题，不是你的设置。过一会儿再试，或者先换个模型。")
}

func aiErrTitle(e *aichat.Error) string {
	if e.Kind == aichat.ErrStatus {
		return trf("服务出错了（%d）", e.Status)
	}
	return tr(e.Error())
}
