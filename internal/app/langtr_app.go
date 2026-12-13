package app

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/aichat"
	"gotero/internal/langtr"
	"gotero/internal/pdf2zh"
)

const (
	extraTitleTr  = "titleTranslation"
	extraAbsTr    = "abstractTranslation"
	prefTrAIModel = "langtr.ai.model"
)

type trField struct {
	Key      string
	Label    string
	Password bool
	Optional bool
	Hint     string
}

type trService struct {
	Kind   string
	Name   string
	Note   string
	Fields []trField
}

var trServices = []trService{
	{Kind: "edge", Name: "微软翻译", Note: "不用密钥，国内可以直连，默认用它"},
	{Kind: "google", Name: "谷歌翻译", Note: "不用密钥，可能连不上"},
	{Kind: "deepl", Name: "DeepL", Note: "密钥以 :fx 结尾的是免费版", Fields: []trField{{Key: "key", Label: "密钥", Password: true}}},
	{Kind: "baidu", Name: "百度翻译", Note: "在百度翻译开放平台申请通用翻译 AppID 和密钥", Fields: []trField{
		{Key: "appid", Label: "AppID"},
		{Key: "key", Label: "密钥", Password: true},
	}},
	{Kind: "tencent", Name: "腾讯翻译君", Note: "腾讯云访问管理里的 SecretId 和 SecretKey", Fields: []trField{
		{Key: "secretid", Label: "SecretId"},
		{Key: "secretkey", Label: "SecretKey", Password: true},
	}},
	{Kind: "youdao", Name: "有道智云", Note: "应用管理里的应用ID和应用密钥", Fields: []trField{
		{Key: "appid", Label: "应用ID"},
		{Key: "key", Label: "应用密钥", Password: true},
	}},
	{Kind: "caiyun", Name: "彩云小译", Note: "控制台里的令牌", Fields: []trField{{Key: "token", Label: "令牌", Password: true}}},
	{Kind: "niutrans", Name: "小牛翻译", Note: "云平台里的 API-KEY", Fields: []trField{{Key: "key", Label: "API-KEY", Password: true}}},
	{Kind: "openai", Name: "OpenAI 兼容接口", Note: "可以接 DeepSeek、通义、本地 Ollama 等", Fields: []trField{
		{Key: "baseurl", Label: "接口地址", Hint: "https://api.openai.com/v1"},
		{Key: "key", Label: "密钥", Password: true},
		{Key: "model", Label: "模型名", Hint: "gpt-4o-mini"},
	}},
	{Kind: "deeplx", Name: "DeepLX", Note: "填自己部署的 DeepLX 服务地址，没设访问令牌就留空", Fields: []trField{
		{Key: "baseurl", Label: "接口地址", Hint: "http://127.0.0.1:1188/translate"},
		{Key: "token", Label: "访问令牌", Password: true, Optional: true},
	}},
	{Kind: "ai", Name: "AI 模型", Note: "直接用 magpie、CC Switch 或 AI 问答里配好的模型"},
}

func trServiceByKind(kind string) trService {
	for _, s := range trServices {
		if s.Kind == kind {
			return s
		}
	}
	return trServices[0]
}

func trServiceName(kind string) string { return trServiceByKind(kind).Name }

func trServiceIndex(kind string) int {
	for i, s := range trServices {
		if s.Kind == kind {
			return i
		}
	}
	return 0
}

func trPrefKey(kind, field string) string {
	return "langtr.key." + kind + "." + field
}

type trBatch struct {
	mu      sync.Mutex
	running bool
	cancel  context.CancelFunc
	done    int
	total   int
}

type langtrState struct {
	mu          sync.Mutex
	engine      *langtr.Engine
	sig         uint64
	kind        string
	svcLabel    string
	fn          trFunc
	client      *http.Client
	sharedCache *pdf2zh.SharedCache
	sharedDir   string
	itemBusy    map[string]bool
	batch       trBatch

	viewOnce sync.Once
	view     *trSignals

	loaded  bool
	inputs  map[string]*ui.Signal[string]
	msg     string
	msgFor  string
	msgKind int
	busy    bool
	edit    trEditState
}

type trSignals struct {
	busyRev  *ui.Signal[int]
	editOpen *ui.Signal[bool]
	editText *ui.Signal[string]
	editMsg  *ui.Signal[string]
	testRev  *ui.Signal[int]
}

func (a *App) trSig() *trSignals {
	a.langtr.viewOnce.Do(func() {
		a.langtr.view = &trSignals{
			busyRev:  ui.NewSignal(0),
			editOpen: ui.NewSignal(false),
			editText: ui.NewSignal(""),
			editMsg:  ui.NewSignal(""),
			testRev:  ui.NewSignal(0),
		}
	})
	return a.langtr.view
}

const (
	trMsgOK = iota + 1
	trMsgBad
)

func (a *App) trAuto() bool {
	return prefBool(a.st.Pref(prefTrAuto, ""), false)
}

func prefBool(v string, def bool) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "true", "1", "yes", "on":
		return true
	case "false", "0", "no", "off":
		return false
	}
	return def
}

func (a *App) trTarget() string {
	v := strings.TrimSpace(a.st.Pref(prefTrTo, trDefaultTo))
	if v == "" {
		return trDefaultTo
	}
	return v
}

func trValidKind(kind string) bool {
	return kind == "ai" || langtr.Valid(langtr.Provider(kind))
}

func (a *App) trKind() string {
	a.langtr.mu.Lock()
	kind := a.langtr.kind
	a.langtr.mu.Unlock()
	if kind != "" {
		return kind
	}
	kind = strings.TrimSpace(a.st.Pref(prefTrSvc, trDefaultSvc))
	if !trValidKind(kind) {
		return trDefaultSvc
	}
	return kind
}

func (a *App) openTranslateSettings() {
	a.openPluginPage(builtinPluginKey("translate"))
}

func (a *App) trAIModelSel() string {
	if a.st == nil {
		return ""
	}
	sel := strings.TrimSpace(a.st.Pref(prefTrAIModel, ""))
	if sel == "" {
		sel = a.st.Pref(aichat.PrefDefault, "")
	}
	return sel
}

func (a *App) trAIResolve() (aichat.Provider, string, bool) {
	return aichat.Resolve(a.aiProviders(), a.trAIModelSel())
}

type aiTrService struct {
	client   *http.Client
	provider aichat.Provider
	model    string
}

func (s *aiTrService) Name() string {
	return "ai:" + s.provider.ID + "/" + s.model
}

func (s *aiTrService) ChunkRunes() int { return 4000 }

func (s *aiTrService) Translate(ctx context.Context, req langtr.Request) (langtr.Result, error) {
	msgs := []aichat.Message{
		{Role: "system", Content: langtr.LLMPrompt(req.To)},
		{Role: "user", Content: req.Text},
	}
	out, err := aichat.Stream(ctx, s.client, s.provider, s.model, msgs, nil)
	if err != nil {
		return langtr.Result{}, mapAIErrToLangtr(err, s.Name())
	}
	text := strings.TrimSpace(out)
	if text == "" {
		return langtr.Result{}, &langtr.Error{Kind: langtr.ErrEmptyResult, Service: s.Name()}
	}
	return langtr.Result{Text: text}, nil
}

func mapAIErrToLangtr(err error, service string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &langtr.Error{Kind: langtr.ErrTimeout, Service: service, Err: err}
	}
	if errors.Is(err, context.Canceled) {
		return &langtr.Error{Kind: langtr.ErrCanceled, Service: service, Err: err}
	}
	var ae *aichat.Error
	if errors.As(err, &ae) {
		switch ae.Kind {
		case aichat.ErrConfig:
			return &langtr.Error{Kind: langtr.ErrConfig, Service: service, Err: err}
		case aichat.ErrAuth:
			return &langtr.Error{Kind: langtr.ErrAuth, Service: service, Err: err}
		case aichat.ErrNetwork:
			return &langtr.Error{Kind: langtr.ErrNetwork, Service: service, Err: err}
		case aichat.ErrEmpty:
			return &langtr.Error{Kind: langtr.ErrEmptyResult, Service: service, Err: err}
		case aichat.ErrStatus:
			switch {
			case ae.Status == 429:
				return &langtr.Error{Kind: langtr.ErrRateLimit, Service: service, Err: err}
			case ae.Status == 400 || ae.Status == 422:
				return &langtr.Error{Kind: langtr.ErrBadRequest, Service: service, Err: err}
			case ae.Status >= 500 && ae.Status <= 599:
				return &langtr.Error{Kind: langtr.ErrNetwork, Service: service, Err: err}
			}
		}
	}
	return &langtr.Error{Kind: langtr.ErrOther, Service: service, Err: err}
}

func (a *App) trNewService(kind string, client *http.Client) (langtr.Service, string, error) {
	if kind == "ai" {
		p, model, ok := a.trAIResolve()
		if !ok {
			return nil, trServiceName(kind), &langtr.Error{Kind: langtr.ErrConfig, Service: "ai"}
		}
		return &aiTrService{client: client, provider: p, model: model}, aiSvcTitle(p), nil
	}
	svc, err := langtr.New(langtr.Options{
		Provider: langtr.Provider(kind),
		Cred:     a.trCredential(kind),
		Client:   client,
	})
	return svc, trServiceName(kind), err
}

func (a *App) trCredential(kind string) langtr.Credential {
	get := func(field string) string {
		return strings.TrimSpace(a.st.Pref(trPrefKey(kind, field), ""))
	}
	switch kind {
	case "deepl":
		return langtr.Credential{Key: get("key")}
	case "baidu", "youdao":
		return langtr.Credential{AppID: get("appid"), Key: get("key")}
	case "tencent":
		return langtr.Credential{SecretID: get("secretid"), SecretKey: get("secretkey")}
	case "caiyun":
		return langtr.Credential{Token: get("token")}
	case "niutrans":
		return langtr.Credential{Key: get("key")}
	case "openai":
		return langtr.Credential{BaseURL: get("baseurl"), Key: get("key"), Model: get("model")}
	case "deeplx":
		return langtr.Credential{BaseURL: get("baseurl"), Token: get("token")}
	}
	return langtr.Credential{}
}

func (a *App) trConfigured(kind string) bool {
	if kind == "ai" {
		_, _, ok := a.trAIResolve()
		return ok
	}
	for _, f := range trServiceByKind(kind).Fields {
		if f.Optional {
			continue
		}
		if strings.TrimSpace(a.st.Pref(trPrefKey(kind, f.Key), "")) == "" {
			return false
		}
	}
	return true
}

func (a *App) trNextKind(kind string) string {
	start := trServiceIndex(kind)
	for i := 1; i <= len(trServices); i++ {
		next := trServices[(start+i)%len(trServices)]
		if a.trConfigured(next.Kind) {
			return next.Kind
		}
	}
	return kind
}

func (a *App) trSignature(kind string) uint64 {
	h := fnv.New64a()
	parts := []string{kind, a.trTarget()}
	if kind == "ai" {
		if p, model, ok := a.trAIResolve(); ok {
			parts = append(parts, p.ID, p.Name, p.BaseURL, p.Key, string(p.Protocol), model)
		}
	} else {
		for _, f := range trServiceByKind(kind).Fields {
			parts = append(parts, a.st.Pref(trPrefKey(kind, f.Key), ""))
		}
	}
	for _, s := range parts {
		h.Write([]byte(s))
		h.Write([]byte{0})
	}
	return h.Sum64()
}

func (a *App) trEngine(next bool) (*langtr.Engine, string, error) {
	kind := a.trKind()
	if next {
		kind = a.trNextKind(kind)
		a.langtr.mu.Lock()
		a.langtr.kind = kind
		a.langtr.mu.Unlock()
	}
	sig := a.trSignature(kind)
	a.langtr.mu.Lock()
	if a.langtr.engine != nil && a.langtr.sig == sig {
		e := a.langtr.engine
		label := a.langtr.svcLabel
		a.langtr.mu.Unlock()
		return e, label, nil
	}
	client := a.langtr.client
	a.langtr.mu.Unlock()
	svc, label, err := a.trNewService(kind, client)
	if err != nil {
		return nil, label, err
	}
	e := langtr.NewEngine(svc)
	a.langtr.mu.Lock()
	a.langtr.engine, a.langtr.sig, a.langtr.svcLabel = e, sig, label
	a.langtr.mu.Unlock()
	return e, label, nil
}

func (a *App) trTranslate(ctx context.Context, text string, next bool) (trResult, error) {
	a.langtr.mu.Lock()
	fn := a.langtr.fn
	a.langtr.mu.Unlock()
	if fn != nil {
		return fn(ctx, text, next)
	}
	if strings.TrimSpace(text) == "" {
		return trResult{}, errors.New(tr("没有可翻译的文字"))
	}
	e, label, err := a.trEngine(next)
	if err != nil {
		return trResult{}, err
	}
	res, err := e.Translate(ctx, langtr.Request{Text: text, From: "auto", To: a.trTarget()})
	if err != nil {
		return trResult{}, err
	}
	return trResult{Text: res.Text, Detected: res.Detected, Service: label}, nil
}

func (a *App) trSetFunc(fn trFunc) {
	a.langtr.mu.Lock()
	a.langtr.fn = fn
	a.langtr.engine = nil
	a.langtr.sig = 0
	a.langtr.mu.Unlock()
}

func (a *App) trReset() {
	a.langtr.mu.Lock()
	a.langtr.engine = nil
	a.langtr.sig = 0
	a.langtr.mu.Unlock()
}

func extraValue(extra, key string) string {
	for _, line := range strings.Split(extra, "\n") {
		name, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(name), key) {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func setExtraValue(extra, key, value string) string {
	value = oneLine(value)
	lines := strings.Split(strings.ReplaceAll(extra, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(lines)+1)
	placed := false
	for _, line := range lines {
		name, _, ok := strings.Cut(line, ":")
		if ok && strings.EqualFold(strings.TrimSpace(name), key) {
			if value != "" && !placed {
				out = append(out, key+": "+value)
				placed = true
			}
			continue
		}
		out = append(out, line)
	}
	if value != "" && !placed {
		for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
			out = out[:len(out)-1]
		}
		out = append(out, key+": "+value)
	}
	res := strings.Join(out, "\n")
	return strings.TrimRight(res, "\n")
}

func oneLine(v string) string {
	return strings.Join(strings.Fields(v), " ")
}

func titleTranslation(extra string) string    { return extraValue(extra, extraTitleTr) }
func abstractTranslation(extra string) string { return extraValue(extra, extraAbsTr) }

func (a *App) saveItemExtra(id int64, key, value string) error {
	d, err := a.st.Detail(id)
	if err != nil {
		return err
	}
	extra := fieldValue(d.Fields, "extra")
	next := setExtraValue(extra, key, value)
	if next == extra {
		return nil
	}
	return a.st.SetField(id, "extra", next)
}

func (a *App) trMarkItemBusy(key string, busy bool) {
	a.langtr.mu.Lock()
	if a.langtr.itemBusy == nil {
		a.langtr.itemBusy = map[string]bool{}
	}
	if busy {
		a.langtr.itemBusy[key] = true
	} else {
		delete(a.langtr.itemBusy, key)
	}
	a.langtr.mu.Unlock()
	bumpRev(a.trSig().busyRev)
}

func (a *App) trItemBusy(key string) bool {
	a.langtr.mu.Lock()
	defer a.langtr.mu.Unlock()
	return a.langtr.itemBusy[key]
}

func (a *App) trTranslateItemField(id int64, kind string) {
	if a.inTrash() {
		a.setStatus(tr("回收站里的条目先还原再翻译"))
		return
	}
	key := fmt.Sprintf("%d:%s", id, kind)
	if a.trItemBusy(key) {
		return
	}
	d := a.currentDetail(id)
	if d == nil {
		if e, err := a.st.Detail(id); err == nil {
			d = e
		}
	}
	if d == nil {
		return
	}
	extra := fieldValue(d.Fields, "extra")
	var text, field, label string
	switch kind {
	case "title":
		text, field, label = strings.TrimSpace(d.Title), extraTitleTr, tr("标题")
	case "abstract":
		text, field, label = fieldValue(d.Fields, "abstractNote"), extraAbsTr, tr("摘要")
	}
	if text == "" {
		a.setStatus(trf("没有可翻译的%s", label))
		return
	}
	if extraValue(extra, field) != "" {
		a.setStatus(trf("%s已经有译文了", label))
		return
	}
	a.trMarkItemBusy(key, true)
	a.setStatus(trf("正在翻译%s…", label))
	a.bg(func() {
		defer a.onUI(func() { a.trMarkItemBusy(key, false) })
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		res, err := a.trTranslateCards(ctx, text, false)
		if err != nil {
			a.onUI(func() { a.setStatus(tr("翻译失败：") + err.Error()) })
			return
		}
		a.onUI(func() {
			if err := a.saveItemExtra(id, field, res.Text); err != nil {
				a.setStatus(tr("保存译文失败：") + err.Error())
				return
			}
			a.refreshItem(id)
			a.setStatus(trf("%s译好了", label))
		})
	})
}

func (a *App) trBatchRunning() (int, int, bool) {
	b := &a.langtr.batch
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.done, b.total, b.running
}

func (a *App) trCancelBatch() {
	b := &a.langtr.batch
	b.mu.Lock()
	cancel := b.cancel
	b.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (a *App) trMenuTargets(ids []int64) []int64 {
	out := make([]int64, 0, len(ids))
	for _, id := range a.regularIDs(ids) {
		out = append(out, id)
	}
	return out
}

func (a *App) trTranslateItems(ids []int64, withAbstract bool) {
	if a.inTrash() {
		a.setStatus(tr("回收站里的条目先还原再翻译"))
		return
	}
	targets := a.trMenuTargets(ids)
	if len(targets) == 0 {
		a.setStatus(tr("先选条目"))
		return
	}
	b := &a.langtr.batch
	b.mu.Lock()
	if b.running {
		b.mu.Unlock()
		a.setStatus(tr("已经在翻译了"))
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	b.running, b.cancel, b.done, b.total = true, cancel, 0, 0
	b.mu.Unlock()
	a.setStatus(tr("开始翻译…"))
	a.bg(func() {
		var jobs []trJob
		for _, id := range targets {
			d, err := a.st.Detail(id)
			if err != nil {
				continue
			}
			extra := fieldValue(d.Fields, "extra")
			if title := strings.TrimSpace(d.Title); title != "" && extraValue(extra, extraTitleTr) == "" {
				jobs = append(jobs, trJob{id: id, field: extraTitleTr, text: title})
			}
			if abs := fieldValue(d.Fields, "abstractNote"); withAbstract && abs != "" && extraValue(extra, extraAbsTr) == "" {
				jobs = append(jobs, trJob{id: id, field: extraAbsTr, text: abs})
			}
		}
		b.mu.Lock()
		b.total = len(jobs)
		b.mu.Unlock()
		defer func() {
			cancel()
			b.mu.Lock()
			b.running, b.cancel = false, nil
			b.mu.Unlock()
			stopped := ctx.Err() != nil
			a.onUI(func() {
				if stopped {
					a.setStatus(tr("翻译已取消"))
					return
				}
				a.setStatus(a.trBatchSummary())
			})
		}()
		for i, job := range jobs {
			if ctx.Err() != nil {
				return
			}
			a.trBatchStep(ctx, job, i+1, len(jobs), b)
		}
	})
}

type trJob struct {
	id    int64
	field string
	text  string
}

func (a *App) trBatchStep(ctx context.Context, job trJob, done, total int, b *trBatch) {
	b.mu.Lock()
	b.done = done
	b.mu.Unlock()
	a.onUI(func() { a.setStatus(trf("翻译 %d/%d…", done, total)) })
	tctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	res, err := a.trTranslateCards(tctx, job.text, false)
	if err != nil || ctx.Err() != nil {
		return
	}
	if err := a.saveItemExtra(job.id, job.field, res.Text); err != nil {
		return
	}
	a.onUI(func() {
		if d := a.sig().detail.Peek(); d != nil && d.ID == job.id {
			a.refreshItem(job.id)
		}
	})
}

func (a *App) trBatchSummary() string {
	b := &a.langtr.batch
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.total == 0 {
		return tr("没有需要翻译的条目")
	}
	return trf("翻译完成，共 %d 段", b.total)
}
