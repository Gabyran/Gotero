package aichat

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

type ErrKind int

const (
	ErrConfig ErrKind = iota + 1
	ErrAuth
	ErrNetwork
	ErrStatus
	ErrEmpty
)

type Error struct {
	Kind   ErrKind
	Status int
	Err    error
}

func (e *Error) Error() string {
	switch e.Kind {
	case ErrConfig:
		return "还没配好模型"
	case ErrAuth:
		return "密钥不对或没有权限"
	case ErrNetwork:
		return "连不上服务"
	case ErrEmpty:
		return "服务没有返回内容"
	}
	return fmt.Sprintf("服务出错了（%d）", e.Status)
}

func (e *Error) Hint(host string) string {
	switch e.Kind {
	case ErrConfig:
		return "AI 问答用你自己的模型服务。填好接口地址和密钥，就能问这篇文献。"
	case ErrAuth:
		code := ""
		if e.Status > 0 {
			code = fmt.Sprintf("（%d）", e.Status)
		}
		return host + " 拒绝了这个密钥" + code + "。到设置里换一个再试，问题会留着。"
	case ErrNetwork:
		return host + " 没有回应。看看网络或代理，好了点重试。"
	case ErrEmpty:
		return "这次没拿到回答，点重试再问一次，或者先换个模型。"
	}
	return "是服务那边的问题，不是你的设置。过一会儿再试，或者先换个模型。"
}

func (e *Error) Unwrap() error { return e.Err }

type Message struct {
	Role    string
	Content string
}

var DefaultTransport = &http.Transport{
	Proxy:                 http.ProxyFromEnvironment,
	DialContext:           (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
	ForceAttemptHTTP2:     true,
	MaxIdleConns:          128,
	MaxIdleConnsPerHost:   32,
	MaxConnsPerHost:       32,
	IdleConnTimeout:       90 * time.Second,
	TLSHandshakeTimeout:   15 * time.Second,
	ExpectContinueTimeout: 1 * time.Second,
}

var DefaultClient = &http.Client{
	Transport: DefaultTransport,
	Timeout:   5 * time.Minute,
}

func endpoint(p Provider) string {
	b := strings.TrimRight(strings.TrimSpace(p.BaseURL), "/")
	if p.Protocol == ProtocolAnthropic {
		switch {
		case strings.HasSuffix(b, "/messages"):
			return b
		case strings.HasSuffix(b, "/v1"):
			return b + "/messages"
		}
		return b + "/v1/messages"
	}
	if p.Protocol == ProtocolResponses {
		if strings.HasSuffix(b, "/responses") {
			return b
		}
		return b + "/responses"
	}
	if strings.HasSuffix(b, "/chat/completions") {
		return b
	}
	return b + "/chat/completions"
}

const anthropicMaxTokens = 8192

func requestBody(p Provider, model string, msgs []Message) map[string]any {
	body := map[string]any{"model": model, "stream": true}
	if p.Temperature > 0 {
		body["temperature"] = p.Temperature
	}
	if p.Protocol == ProtocolAnthropic {
		var sys []string
		var list []map[string]string
		for _, m := range msgs {
			if m.Role == "system" {
				sys = append(sys, m.Content)
				continue
			}
			list = append(list, map[string]string{"role": m.Role, "content": m.Content})
		}
		if len(sys) > 0 {
			body["system"] = strings.Join(sys, "\n\n")
		}
		body["messages"] = list
		body["max_tokens"] = anthropicMaxTokens
		return body
	}
	if p.Protocol == ProtocolResponses {
		var input []map[string]string
		var sys []string
		for _, m := range msgs {
			if m.Role == "system" {
				sys = append(sys, m.Content)
				continue
			}
			input = append(input, map[string]string{"role": m.Role, "content": m.Content})
		}
		if len(sys) > 0 {
			body["instructions"] = strings.Join(sys, "\n\n")
		}
		body["input"] = input
		return body
	}
	list := make([]map[string]string, len(msgs))
	for i, m := range msgs {
		list[i] = map[string]string{"role": m.Role, "content": m.Content}
	}
	body["messages"] = list
	return body
}

func Stream(ctx context.Context, client *http.Client, p Provider, model string, msgs []Message, onDelta func(string)) (string, error) {
	if !p.Usable() || strings.TrimSpace(model) == "" {
		return "", &Error{Kind: ErrConfig}
	}
	if client == nil {
		client = DefaultClient
	}
	b, err := json.Marshal(requestBody(p, model, msgs))
	if err != nil {
		return "", &Error{Kind: ErrConfig, Err: err}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint(p), bytes.NewReader(b))
	if err != nil {
		return "", &Error{Kind: ErrConfig, Err: err}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if k := strings.TrimSpace(p.Key); k != "" {
		if p.Protocol == ProtocolAnthropic {
			req.Header.Set("x-api-key", k)
			if req.URL.Hostname() != "api.anthropic.com" {
				req.Header.Set("Authorization", "Bearer "+k)
			}
		} else {
			req.Header.Set("Authorization", "Bearer "+k)
		}
	}
	if p.Protocol == ProtocolAnthropic {
		req.Header.Set("anthropic-version", "2023-06-01")
	}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", &Error{Kind: ErrNetwork, Err: err}
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return "", &Error{Kind: ErrAuth, Status: resp.StatusCode}
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return "", &Error{Kind: ErrStatus, Status: resp.StatusCode}
	}
	var out strings.Builder
	emit := func(s string) {
		if s == "" {
			return
		}
		out.WriteString(s)
		if onDelta != nil {
			onDelta(s)
		}
	}
	if !strings.Contains(resp.Header.Get("Content-Type"), "event-stream") {
		body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		if err != nil {
			return "", &Error{Kind: ErrNetwork, Err: err}
		}
		emit(wholeText(body))
	} else if err := readSSE(resp.Body, emit); err != nil {
		if ctx.Err() != nil {
			return out.String(), ctx.Err()
		}
		return out.String(), err
	}
	if strings.TrimSpace(out.String()) == "" {
		return "", &Error{Kind: ErrEmpty}
	}
	return out.String(), nil
}

type sseChunk struct {
	Type    string `json:"type"`
	Delta   any    `json:"delta"`
	Choices []struct {
		Delta struct {
			Content string `json:"content"`
		} `json:"delta"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func readSSE(r io.Reader, emit func(string)) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		data, ok := strings.CutPrefix(line, "data:")
		if !ok {
			continue
		}
		data = strings.TrimSpace(data)
		if data == "[DONE]" {
			return nil
		}
		var c sseChunk
		if json.Unmarshal([]byte(data), &c) != nil {
			continue
		}
		if c.Error != nil && c.Error.Message != "" {
			return &Error{Kind: ErrStatus, Err: errors.New(c.Error.Message)}
		}
		if c.Type == "response.output_text.delta" {
			if s, ok := c.Delta.(string); ok {
				emit(s)
			}
			continue
		}
		if c.Type == "content_block_delta" {
			if d, ok := c.Delta.(map[string]any); ok {
				if s, ok := d["text"].(string); ok {
					emit(s)
				}
			}
			continue
		}
		if c.Type == "message_stop" {
			return nil
		}
		if c.Type == "response.failed" || c.Type == "error" {
			return &Error{Kind: ErrStatus}
		}
		for _, ch := range c.Choices {
			emit(ch.Delta.Content)
		}
	}
	if err := sc.Err(); err != nil {
		return &Error{Kind: ErrNetwork, Err: err}
	}
	return nil
}

func wholeText(body []byte) string {
	var v struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		OutputText string `json:"output_text"`
		Type       string `json:"type"`
		Content    []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Output []struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"output"`
	}
	if json.Unmarshal(body, &v) != nil {
		return ""
	}
	if len(v.Choices) > 0 {
		return v.Choices[0].Message.Content
	}
	if v.OutputText != "" {
		return v.OutputText
	}
	if v.Type == "message" {
		var b strings.Builder
		for _, c := range v.Content {
			if c.Type == "text" {
				b.WriteString(c.Text)
			}
		}
		return b.String()
	}
	var b strings.Builder
	for _, o := range v.Output {
		for _, c := range o.Content {
			if c.Type == "output_text" {
				b.WriteString(c.Text)
			}
		}
	}
	return b.String()
}
