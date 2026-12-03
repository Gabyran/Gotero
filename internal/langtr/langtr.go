package langtr

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"
)

type Request struct {
	Text string
	From string
	To   string
}

type Result struct {
	Text     string
	Detected string
}

type Service interface {
	Name() string
	Translate(ctx context.Context, req Request) (Result, error)
}

type Provider string

const (
	Google   Provider = "google"
	Edge     Provider = "edge"
	DeepL    Provider = "deepl"
	DeepLX   Provider = "deeplx"
	Baidu    Provider = "baidu"
	Tencent  Provider = "tencent"
	Youdao   Provider = "youdao"
	Caiyun   Provider = "caiyun"
	Niutrans Provider = "niutrans"
	OpenAI   Provider = "openai"
)

type Credential struct {
	AppID     string
	Key       string
	SecretID  string
	SecretKey string
	Token     string
	BaseURL   string
	Model     string
}

type Options struct {
	Provider Provider
	Cred     Credential
	Client   *http.Client
	Endpoint string
	Now      func() time.Time
}

func Valid(p Provider) bool {
	switch p {
	case Google, Edge, DeepL, DeepLX, Baidu, Tencent, Youdao, Caiyun, Niutrans, OpenAI:
		return true
	}
	return false
}

func New(opts Options) (Service, error) {
	switch opts.Provider {
	case Google:
		return newGoogle(opts), nil
	case Edge:
		return newEdge(opts), nil
	case DeepL:
		return newDeepL(opts)
	case DeepLX:
		return newDeepLX(opts)
	case Baidu:
		return newBaidu(opts)
	case Tencent:
		return newTencent(opts)
	case Youdao:
		return newYoudao(opts)
	case Caiyun:
		return newCaiyun(opts)
	case Niutrans:
		return newNiutrans(opts)
	case OpenAI:
		return newOpenAI(opts)
	}
	return nil, &Error{Kind: ErrConfig}
}

type Engine struct {
	svc      Service
	cache    cache
	interval time.Duration
	Timeout  time.Duration
	now      func() time.Time
	sleep    func(context.Context, time.Duration) error

	mu   sync.Mutex
	last time.Time
}

func NewEngine(svc Service) *Engine {
	e := &Engine{svc: svc, Timeout: 25 * time.Second, now: time.Now}
	e.cache.init(200)
	e.sleep = sleepCtx
	e.interval = defaultInterval(svc.Name())
	return e
}

func (e *Engine) Service() Service { return e.svc }

func (e *Engine) Translate(ctx context.Context, req Request) (Result, error) {
	name := e.svc.Name()
	text := Clean(req.Text)
	if text == "" {
		return Result{}, &Error{Kind: ErrEmpty, Service: name}
	}
	from, to := normalizeLang(req.From), normalizeLang(req.To)
	if to == "auto" {
		to = "zh-CN"
	}
	key := cacheKey(name, from, to, text)
	if r, ok := e.cache.get(key); ok {
		return r, nil
	}
	if _, ok := ctx.Deadline(); !ok && e.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, e.Timeout)
		defer cancel()
	}
	chunks := splitChunks(text, chunkRunes(e.svc))
	texts := make([]string, 0, len(chunks))
	detected := ""
	for _, ch := range chunks {
		res, err := e.call(ctx, Request{Text: ch.text, From: from, To: to})
		if err != nil {
			return Result{}, err
		}
		if detected == "" {
			detected = normalizeLang(res.Detected)
			if detected == "auto" {
				detected = ""
			}
		}
		texts = append(texts, res.Text)
	}
	res := Result{Text: joinChunks(chunks, texts, to), Detected: detected}
	if strings.TrimSpace(res.Text) == "" {
		return Result{}, &Error{Kind: ErrEmptyResult, Service: name}
	}
	e.cache.put(key, res)
	return res, nil
}

func (e *Engine) call(ctx context.Context, req Request) (Result, error) {
	var last error
	for attempt := 0; attempt < 2; attempt++ {
		if err := e.wait(ctx); err != nil {
			return Result{}, err
		}
		res, err := e.svc.Translate(ctx, req)
		if err == nil {
			if strings.TrimSpace(res.Text) == "" {
				return Result{}, &Error{Kind: ErrEmptyResult, Service: e.svc.Name()}
			}
			return res, nil
		}
		last = err
		if !retryable(err) || ctx.Err() != nil {
			break
		}
		if attempt == 0 {
			if err := e.sleep(ctx, 150*time.Millisecond); err != nil {
				return Result{}, err
			}
		}
	}
	return Result{}, last
}

func (e *Engine) wait(ctx context.Context) error {
	if e.interval <= 0 {
		return nil
	}
	e.mu.Lock()
	now := e.now()
	if e.last.IsZero() {
		e.last = now
		e.mu.Unlock()
		return nil
	}
	next := e.last.Add(e.interval)
	if !now.Before(next) {
		e.last = now
		e.mu.Unlock()
		return nil
	}
	e.last = next
	e.mu.Unlock()
	return e.sleep(ctx, next.Sub(now))
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctxError("", ctx.Err())
	case <-t.C:
		return nil
	}
}

func defaultInterval(name string) time.Duration {
	switch name {
	case "google":
		return 250 * time.Millisecond
	case "edge":
		return 300 * time.Millisecond
	case "deepl", "deeplx":
		return 250 * time.Millisecond
	case "baidu":
		return time.Second
	case "youdao", "caiyun", "niutrans":
		return 500 * time.Millisecond
	case "tencent", "openai":
		return 200 * time.Millisecond
	}
	return 250 * time.Millisecond
}

func chunkRunes(svc Service) int {
	if s, ok := svc.(interface{ ChunkRunes() int }); ok {
		if n := s.ChunkRunes(); n > 0 {
			return n
		}
	}
	return 1800
}
