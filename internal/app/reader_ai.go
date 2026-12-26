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
	rev      *aiReveal

	run     *aiRun
	err     error
	errHost string
	took    map[int64]time.Duration

	pages    []aichat.Page
	pagesGen uint64

	mdSrc  map[string]*html.Node
	status string

	sigOnce     sync.Once
	revSig      *ui.Signal[int]
	streamSig   *ui.Signal[int]
	inputSig    *ui.Signal[string]
	pickOpenSig *ui.Signal[bool]
	pickQSig    *ui.Signal[string]
	pickRailSig *ui.Signal[string]
	pickRevSig  *ui.Signal[int]
}

func (k *aiPane) initSigs() {
	k.sigOnce.Do(func() {
		k.revSig = ui.NewSignal(0)
		k.streamSig = ui.NewSignal(0)
		k.inputSig = ui.NewSignal(k.input)
		k.pickOpenSig = ui.NewSignal(k.pickOpen)
		k.pickQSig = ui.NewSignal(k.pickQ)
		rail := k.pickRail
		if rail == "" {
			rail = "all"
		}
		k.pickRailSig = ui.NewSignal(rail)
		k.pickRevSig = ui.NewSignal(0)
	})
}

func (k *aiPane) bump() {
	if k.revSig != nil {
		bumpRev(k.revSig)
	}
}

func (k *aiPane) bumpStream() {
	if k.streamSig != nil {
		bumpRev(k.streamSig)
	}
}

func (k *aiPane) setInput(v string) {
	k.input = v
	if k.inputSig != nil {
		k.inputSig.Set(v)
	}
}

type aiReveal struct {
	msg   int64
	shown int
	carry float64
	last  time.Time
}

func (rv *aiReveal) stepAt(now time.Time, reduceMotion bool, src string) (string, bool) {
	if rv.shown > len(src) || reduceMotion {
		rv.shown = len(src)
	}
	if rv.shown >= len(src) {
		rv.last = time.Time{}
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
		rv.shown = aiCompleteMathPrefix(src, rv.shown)
	}
	return src[:rv.shown], rv.shown < len(src)
}

func aiCompleteMathPrefix(src string, shown int) int {
	if shown <= 0 || shown >= len(src) {
		return shown
	}
	i := 0
	for i < shown {
		if src[i] == '`' {
			n := 0
			for i+n < len(src) && src[i+n] == '`' {
				n++
			}
			j := i + n
			closed := false
			for j < len(src) {
				if src[j] != '`' {
					j++
					continue
				}
				k := 0
				for j+k < len(src) && src[j+k] == '`' {
					k++
				}
				if k == n {
					i = j + k
					closed = true
					break
				}
				j += k
			}
			if !closed {
				return shown
			}
			continue
		}
		var closeDelim string
		openLen := 0
		switch {
		case strings.HasPrefix(src[i:], "\\("):
			closeDelim, openLen = "\\)", 2
		case strings.HasPrefix(src[i:], "\\["):
			closeDelim, openLen = "\\]", 2
		case strings.HasPrefix(src[i:], "$$"):
			closeDelim, openLen = "$$", 2
		case src[i] == '$' && (i == 0 || src[i-1] != '\\') && i+1 < len(src) && src[i+1] != ' ' && src[i+1] != '\n':
			closeDelim, openLen = "$", 1
		}
		if openLen == 0 {
			i++
			continue
		}
		end := strings.Index(src[i+openLen:], closeDelim)
		if end < 0 {
			i += openLen
			continue
		}
		closeEnd := i + openLen + end + len(closeDelim)
		if closeEnd > shown {
			return closeEnd
		}
		i = closeEnd
	}
	return shown
}

func (rv *aiReveal) peek(src string) (string, bool) {
	if rv.shown >= len(src) {
		return src, false
	}
	return src[:rv.shown], true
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
	ap := *r.aiPtr()
	if ap == nil {
		return
	}
	ap.pagesGen++
	ap.pages = nil
}

func (r *nativeReader) aiState() *aiPane {
	p := r.aiPtr()
	if *p == nil {
		*p = &aiPane{took: map[int64]time.Duration{}, mdSrc: map[string]*html.Node{}}
	}
	return *p
}

func (r *nativeReader) aiKeepLoaded() bool {
	if r == nil {
		return false
	}
	ap := *r.aiPtr()
	if ap == nil {
		return false
	}
	if ap.run != nil && !ap.run.done {
		return true
	}
	if ap.inputSig != nil && strings.TrimSpace(ap.inputSig.Peek()) != "" {
		return true
	}
	return strings.TrimSpace(ap.input) != ""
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
	r.aiLoadInit()
}

func (r *nativeReader) aiLoadInit() {
	k := r.aiState()
	if k.loaded || r.opts.NoteDB == nil {
		return
	}
	k.loaded = true
	id, err := r.wp3bDetailItem()
	if err != nil {
		k.status = err.Error()
		return
	}
	k.item = id
	k.convs, _ = r.opts.NoteDB.AIConversations(id)
	if len(k.convs) > 0 && k.conv == 0 {
		k.conv = k.convs[0].ID
		k.msgs, _ = r.opts.NoteDB.AIMessages(k.conv)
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
	k.bump()
}

func (r *nativeReader) aiNewConv() {
	r.aiOpenConv(0)
	k := r.aiState()
	k.noSel = ""
	k.setInput("")
	k.bump()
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
	if d, err := r.wp3bItemDetail(); err == nil && d != nil {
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
		k.bump()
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
			k.bump()
			return
		}
		k.conv = id
	}
	if _, err := db.AddAIMessage(store.AIMessage{Conv: k.conv, Role: "user", Text: question, Quote: quote}); err != nil {
		k.status = err.Error()
		k.bump()
		return
	}
	k.setInput("")
	k.msgs, _ = db.AIMessages(k.conv)
	r.aiReloadConvs()
	r.aiGenerate(len(k.msgs)-1, 0)
	k.bump()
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
	k.bump()
}

func (r *nativeReader) aiPromptOptions() aichat.PromptOptions {
	if r.opts.NoteDB == nil {
		return aichat.PromptOptions{}
	}
	db := r.opts.NoteDB
	return aichat.PromptOptions{
		TextBudget:   aichat.ParseTextBudget(db.Pref(aichat.PrefTextBudget, "")),
		SystemPrompt: db.Pref(aichat.PrefSystemPrompt, ""),
		Language:     db.Pref(aichat.PrefLanguage, ""),
		NoFollowUps:  !db.PrefBool(aichat.PrefFollowUps, true),
	}
}

func (r *nativeReader) aiQuickPrompts() []aichat.QuickPrompt {
	raw := ""
	if r.opts.NoteDB != nil {
		raw = r.opts.NoteDB.Pref(aichat.PrefPrompts, "")
	}
	if custom := aichat.ParseQuickPrompts(raw); len(custom) > 0 {
		return custom
	}
	defs := aichat.DefaultQuickPrompts()
	for i := range defs {
		defs[i].Name = tr(defs[i].Name)
		defs[i].Content = tr(defs[i].Content)
	}
	return defs
}

func (r *nativeReader) aiGenerate(upTo int, replace int64) {
	k := r.aiState()
	prov, model, ok := r.aiResolve()
	if !ok {
		k.err = &aichat.Error{Kind: aichat.ErrConfig}
		k.bump()
		return
	}
	paper := r.aiPaper()
	history := r.aiHistory(upTo)
	promptOpts := r.aiPromptOptions()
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
	k.bump()
	k.bumpStream()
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
				k.bumpStream()
			}
		})
		paper.Pages = pages
		msgs := aichat.BuildMessagesWithOptions(paper, history, promptOpts)
		text, err := aichat.Stream(ctx, nil, prov, model, msgs, func(d string) {
			app.onUI(func() {
				if !run.done {
					run.partial.WriteString(d)
					k.bumpStream()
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
		k.bump()
		k.bumpStream()
		return
	}
	stopped := err != nil
	if stopped {
		text = run.partial.String()
	}
	db := r.opts.NoteDB
	if db == nil || strings.TrimSpace(text) == "" {
		k.bump()
		k.bumpStream()
		return
	}
	if run.replace != 0 {
		db.DeleteAIMessage(run.replace)
	}
	id, err := db.AddAIMessage(store.AIMessage{Conv: run.conv, Role: "assistant", Text: text, Model: run.model})
	if err != nil {
		k.status = err.Error()
		k.bump()
		k.bumpStream()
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
	k.bump()
	k.bumpStream()
}

func (r *nativeReader) aiStop() {
	ap := *r.aiPtr()
	if ap == nil || ap.run == nil {
		return
	}
	run := ap.run
	if run.cancel != nil {
		run.cancel()
	}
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
		r.wp3bBump()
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
					k.bump()
				}
				return
			}
		}
	}
	if !r.sel.Empty() {
		if r.addAnnotationComment(nreader.TypeHighlight, body) {
			k.status = tr("已存成选中原文的批注")
			k.bump()
		}
		return
	}
	page := r.currentPage()
	r.addNoteAt(page, nreader.Point{X: 24, Y: 24})
	if r.active != "" {
		r.setComment(r.active, body)
		pageLabel := strconv.Itoa(page + 1)
		if page >= 0 && page < len(r.labels) && r.labels[page] != "" {
			pageLabel = r.labels[page]
		}
		k.status = fmt.Sprintf(tr("已存成第 %s 页的便签"), pageLabel)
		k.bump()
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
