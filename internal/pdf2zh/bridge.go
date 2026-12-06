package pdf2zh

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"
)

// ChatMessage matches OpenAI's chat message format.
type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// ChatFunc executes a chat completion request using Gotero's configured AI provider
// (e.g. Anthropic/Claude, OpenAI Responses, Magpie, CC Switch).
type ChatFunc func(ctx context.Context, messages []ChatMessage) (string, error)

// openAIBridge runs an ephemeral loopback-only OpenAI-compatible HTTP server
// scoped strictly to a single BabelDOC translation job.
type openAIBridge struct {
	baseURL string
	token   string
	srv     *http.Server
	ln      net.Listener
}

func startOpenAIBridge(chat ChatFunc, tr Translator, fromLang, toLang string) (*openAIBridge, error) {
	if chat == nil && tr == nil {
		return nil, errors.New("pdf2zh: bridge requires chat or translator function")
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return nil, fmt.Errorf("pdf2zh: generate bridge token: %w", err)
	}
	token := "gotero-" + hex.EncodeToString(raw[:])

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("pdf2zh: listen loopback bridge: %w", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		auth := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(auth), []byte(token)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req struct {
			Model    string `json:"model"`
			Stream   bool   `json:"stream"`
			Messages []struct {
				Role    string `json:"role"`
				Content any    `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&req); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		msgs := make([]ChatMessage, 0, len(req.Messages))
		for _, m := range req.Messages {
			msgs = append(msgs, ChatMessage{
				Role:    m.Role,
				Content: flattenContent(m.Content),
			})
		}

		var out string
		var callErr error
		if chat != nil {
			out, callErr = chat(r.Context(), msgs)
		} else {
			src := extractTranslateSource(msgs)
			out, callErr = tr(r.Context(), src, fromLang, toLang)
		}
		if callErr != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadGateway)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": map[string]any{"message": callErr.Error(), "type": "upstream_error"},
			})
			return
		}

		model := req.Model
		if model == "" {
			model = "gotero-bridge"
		}
		now := time.Now().Unix()

		if req.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Cache-Control", "no-cache")
			chunk := map[string]any{
				"id":      "chatcmpl-gotero",
				"object":  "chat.completion.chunk",
				"created": now,
				"model":   model,
				"choices": []map[string]any{{
					"index": 0,
					"delta": map[string]any{"role": "assistant", "content": out},
				}},
			}
			b1, _ := json.Marshal(chunk)
			_, _ = fmt.Fprintf(w, "data: %s\n\n", b1)

			doneChunk := map[string]any{
				"id":      "chatcmpl-gotero",
				"object":  "chat.completion.chunk",
				"created": now,
				"model":   model,
				"choices": []map[string]any{{
					"index":         0,
					"delta":         map[string]any{},
					"finish_reason": "stop",
				}},
			}
			b2, _ := json.Marshal(doneChunk)
			_, _ = fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", b2)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":      "chatcmpl-gotero",
			"object":  "chat.completion",
			"created": now,
			"model":   model,
			"choices": []map[string]any{{
				"index":         0,
				"message":       map[string]any{"role": "assistant", "content": out},
				"finish_reason": "stop",
			}},
		})
	})

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() { _ = srv.Serve(ln) }()

	return &openAIBridge{
		baseURL: "http://" + ln.Addr().String() + "/v1",
		token:   token,
		srv:     srv,
		ln:      ln,
	}, nil
}

func (b *openAIBridge) Close() {
	if b == nil {
		return
	}
	if b.srv != nil {
		_ = b.srv.Close()
	}
	if b.ln != nil {
		_ = b.ln.Close()
	}
}

func flattenContent(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []any:
		var sb strings.Builder
		for _, part := range x {
			if m, ok := part.(map[string]any); ok {
				if t, ok := m["text"].(string); ok {
					sb.WriteString(t)
				}
			}
		}
		return sb.String()
	default:
		return ""
	}
}

// extractTranslateSource extracts the raw source paragraph from BabelDOC's prompt
// when routing through a non-LLM machine translator (Edge/Google/DeepL/Baidu/etc.).
func extractTranslateSource(msgs []ChatMessage) string {
	var user string
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "user" && strings.TrimSpace(msgs[i].Content) != "" {
			user = msgs[i].Content
			break
		}
	}
	// BabelDOC's standard prompt wraps the source after "Source Text:" or inside <source>...</source>.
	if i := strings.Index(user, "<source>"); i >= 0 {
		rest := user[i+len("<source>"):]
		if j := strings.Index(rest, "</source>"); j >= 0 {
			return strings.TrimSpace(rest[:j])
		}
	}
	for _, marker := range []string{"Source Text:", "Source text:", "Text to translate:"} {
		if i := strings.LastIndex(user, marker); i >= 0 {
			tail := strings.TrimSpace(user[i+len(marker):])
			if tail != "" {
				return tail
			}
		}
	}
	return strings.TrimSpace(user)
}
