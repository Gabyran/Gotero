package langtr

import (
	"context"
	"net/http"
	"strings"
)

type openAI struct {
	client   *http.Client
	endpoint string
	key      string
	model    string
}

func newOpenAI(opts Options) (*openAI, error) {
	base := strings.TrimSpace(opts.Cred.BaseURL)
	if base == "" {
		base = strings.TrimSpace(opts.Endpoint)
	}
	if base == "" {
		return nil, &Error{Kind: ErrConfig, Service: "openai"}
	}
	model := strings.TrimSpace(opts.Cred.Model)
	if model == "" {
		return nil, &Error{Kind: ErrConfig, Service: "openai"}
	}
	return &openAI{client: opts.Client, endpoint: openAIChatURL(base), key: strings.TrimSpace(opts.Cred.Key), model: model}, nil
}

func (s *openAI) Name() string { return "openai" }

func (s *openAI) ChunkRunes() int { return 4000 }

func (s *openAI) Translate(ctx context.Context, req Request) (Result, error) {
	payload := map[string]any{
		"model": s.model,
		"messages": []map[string]string{
			{"role": "system", "content": openAIPrompt(req.To)},
			{"role": "user", "content": req.Text},
		},
		"temperature": 0.2,
		"stream":      false,
	}
	r, err := jsonRequest(ctx, http.MethodPost, s.endpoint, payload)
	if err != nil {
		return Result{}, &Error{Kind: ErrConfig, Service: s.Name(), Err: err}
	}
	if s.key != "" {
		r.Header.Set("Authorization", "Bearer "+s.key)
	}
	body, err := doRequest(ctx, s.client, r, s.Name())
	if err != nil {
		return Result{}, err
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Error *struct {
			Message string `json:"message"`
			Type    string `json:"type"`
		} `json:"error"`
	}
	if err := decodeJSON(body, &out); err != nil {
		return Result{}, err
	}
	if out.Error != nil && out.Error.Message != "" {
		kind := ErrOther
		msg := strings.ToLower(out.Error.Message)
		if strings.Contains(msg, "key") || strings.Contains(msg, "auth") || strings.Contains(msg, "401") {
			kind = ErrAuth
		}
		return Result{}, &Error{Kind: kind, Service: s.Name(), Detail: "error"}
	}
	if len(out.Choices) == 0 {
		return Result{}, emptyResult(s.Name())
	}
	text := strings.TrimSpace(out.Choices[0].Message.Content)
	if text == "" {
		return Result{}, emptyResult(s.Name())
	}
	return Result{Text: text}, nil
}

func openAIChatURL(base string) string {
	b := strings.TrimRight(strings.TrimSpace(base), "/")
	if strings.HasSuffix(b, "/chat/completions") {
		return b
	}
	return b + "/chat/completions"
}

func openAIPrompt(to string) string {
	return LLMPrompt(to)
}

func LLMPrompt(to string) string {
	return "你是学术文献翻译助手。把用户给出的文字翻译成" + TargetName(to) +
		"。只输出译文本身，不要解释，不要重复原文，不要加引号。保留人名、书名、术语等专有名词的写法和原文语言，" +
		"保留方括号编号、页码、脚注符号等引文标记。"
}
