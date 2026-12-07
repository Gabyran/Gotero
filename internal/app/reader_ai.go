//go:build mygo_v0_pending

package app

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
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
	list     ui.ListState
	rev      *aiReveal

	run     *aiRun
	err     error
	errHost string
	took    map[int64]time.Duration

	pages    []aichat.Page
	pagesGen uint64

	mdSrc  map[string]*html.Node
	status string
}

type aiReveal struct {
	msg   int64
	shown int
	carry float64
	last  time.Time
}

func (rv *aiReveal) step(c *ui.Context, src string) (string, bool) {
	now := c.Now()
	if rv.shown > len(src) || c.Preferences().ReduceMotion {
		rv.shown = len(src)
	}
	if rv.shown >= len(src) {
		rv.last = now
		return src, false
	}
	dt := now.Sub(rv.last)
	if rv.last.IsZero() || dt > 100*time.Millisecond {
		dt = 16 * time.Millisecond
	}
	rv.last = now
	rate := max(float64(len(src)-rv.shown)/0.25, 240)
	rv.carry += rate * dt.Seconds()
	if n := int(rv.carry); n > 0 {
		rv.carry -= float64(n)
		rv.shown = min(rv.shown+n, len(src))
		for rv.shown < len(src) && !utf8.RuneStart(src[rv.shown]) {
			rv.shown++
		}
	}
	return src[:rv.shown], rv.shown < len(src)
}

type aiPhase int

const (
	aiReading aiPhase = iota + 1
	aiWriting
)

type aiRun struct {
	conv    int64
	replace int64
	model   string
	started time.Time
	cancel  context.CancelFunc
	phase   aiPhase
	partial strings.Builder
	done    bool
}

func (r *nativeReader) aiInvalidatePages() {
	if r.ai == nil {
		return
	}
	r.ai.pagesGen++
	r.ai.pages = nil
}

func (r *nativeReader) aiState() *aiPane {
	if r.ai == nil {
		r.ai = &aiPane{list: ui.ListState{FollowEnd: true, FollowAnimation: &ui.Smooth}, took: map[int64]time.Duration{}, mdSrc: map[string]*html.Node{}}
	}
	return r.ai
}

func (r *nativeReader) aiKeepLoaded() bool {
	if r == nil || r.ai == nil {
		return false
	}
	if r.ai.run != nil && !r.ai.run.done {
		return true
	}
	return strings.TrimSpace(r.ai.input) != ""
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
	r.aiStop()
	k := r.aiState()
	k.conv, k.err = id, nil
	k.msgs = nil
	if id != 0 && r.opts.NoteDB != nil {
		k.msgs, _ = r.opts.NoteDB.AIMessages(id)
	}
	k.rev = nil
	k.list.ScrollToEnd()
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
	if question == "" || k.run != nil || r.opts.NoteDB == nil {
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
	if k.run != nil || len(k.msgs) == 0 {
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
	app := r.opts.App
	if app == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	pages, pagesGen := k.pages, k.pagesGen
	run := &aiRun{conv: k.conv, replace: replace, model: model, started: time.Now(), cancel: cancel, phase: aiWriting}
	if pages == nil {
		run.phase = aiReading
	}
	k.run = run
	k.rev = &aiReveal{}
	k.errHost = aiHost(prov.BaseURL)
	k.list.ScrollToEnd()
	go func() {
		cachePages := false
		if pages == nil && tl != nil {
			pages, cachePages = aiReadPages(ctx, tl, n, labels)
		}
		app.onUI(func() {
			if cachePages && pages != nil && pagesGen == k.pagesGen {
				k.pages = pages
			}
			if !run.done {
				run.phase = aiWriting
			}
		})
		paper.Pages = pages
		msgs := aichat.BuildMessages(paper, history, 0)
		text, err := aichat.Stream(ctx, nil, prov, model, msgs, func(d string) {
			app.onUI(func() {
				if !run.done {
					run.partial.WriteString(d)
				}
			})
		})
		app.onUI(func() { r.aiFinish(run, text, err) })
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

func (r *nativeReader) aiFinish(run *aiRun, text string, err error) {
	if run.done {
		return
	}
	run.done = true
	k := r.aiState()
	if k.run == run {
		k.run = nil
	}
	rev := k.rev
	k.rev = nil
	if err != nil && !errors.Is(err, context.Canceled) {
		k.err = err
		return
	}
	stopped := err != nil
	if stopped {
		text = run.partial.String()
	}
	db := r.opts.NoteDB
	if db == nil || strings.TrimSpace(text) == "" {
		return
	}
	if run.replace != 0 {
		db.DeleteAIMessage(run.replace)
	}
	id, err := db.AddAIMessage(store.AIMessage{Conv: run.conv, Role: "assistant", Text: text, Model: run.model})
	if err != nil {
		k.status = err.Error()
		return
	}
	if !stopped {
		k.took[id] = time.Since(run.started)
		if rev != nil {
			rev.msg, k.rev = id, rev
		}
	}
	if run.conv == k.conv {
		k.msgs, _ = db.AIMessages(k.conv)
	}
	r.aiReloadConvs()
}

func (r *nativeReader) aiStop() {
	if r.ai == nil || r.ai.run == nil {
		return
	}
	run := r.ai.run
	run.cancel()
	r.aiFinish(run, "", context.Canceled)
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
