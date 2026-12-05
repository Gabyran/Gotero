package bilingual

import (
	"context"
	"strconv"
	"strings"
)

// StreamFunc invokes an LLM streaming chat call, invoking onDelta for each text chunk.
type StreamFunc func(ctx context.Context, msgs []Message, onDelta func(string)) (string, error)

// BatchTranslator translates 1 or more units in a single LLM request, reporting
// live streaming previews via onPartial and per-unit completion via onDone.
type BatchTranslator func(ctx context.Context, batch []Unit, onPartial func(key, text string), onDone func(key, text string)) (map[string]string, error)

// NewBatchTranslator wraps a streaming LLM function into a BatchTranslator that
// packs multiple paragraphs into one request and parses streaming <u id="N">...</u>
// segments incrementally as tokens arrive.
func NewBatchTranslator(prompt, from, to string, stream StreamFunc) BatchTranslator {
	return func(ctx context.Context, batch []Unit, onPartial func(key, text string), onDone func(key, text string)) (map[string]string, error) {
		if len(batch) == 0 {
			return map[string]string{}, nil
		}
		if len(batch) == 1 {
			u := batch[0]
			msgs := Messages(prompt, u, from, to)
			var acc strings.Builder
			full, err := stream(ctx, msgs, func(delta string) {
				if delta == "" {
					return
				}
				acc.WriteString(delta)
				if onPartial != nil {
					if s := strings.TrimSpace(acc.String()); s != "" {
						onPartial(u.Key, s)
					}
				}
			})
			if err != nil {
				return nil, err
			}
			text := Clean(full)
			if strings.TrimSpace(text) == "" {
				return nil, errEmpty
			}
			if onDone != nil {
				onDone(u.Key, text)
			}
			return map[string]string{u.Key: text}, nil
		}

		keys := make([]string, len(batch))
		for i, u := range batch {
			keys[i] = u.Key
		}
		parser := newBatchParser(keys, onPartial, onDone)
		msgs := BatchMessages(prompt, batch, from, to)
		_, err := stream(ctx, msgs, func(delta string) {
			if delta != "" {
				parser.Feed(delta)
			}
		})
		if err != nil {
			// Return whatever units were already cleanly closed before the error
			// so completed paragraphs are never lost on mid-stream network drops.
			return parser.results, err
		}
		parser.Finish()
		return parser.results, nil
	}
}

type batchParser struct {
	keys      []string
	onPartial func(key, text string)
	onDone    func(key, text string)
	results   map[string]string

	buf    string
	curID  int // 1-based; 0 means outside <u ...>
	curTxt strings.Builder
}

func newBatchParser(keys []string, onPartial, onDone func(key, text string)) *batchParser {
	return &batchParser{
		keys:      keys,
		onPartial: onPartial,
		onDone:    onDone,
		results:   make(map[string]string, len(keys)),
	}
}

func (p *batchParser) keyFor(id int) (string, bool) {
	if id < 1 || id > len(p.keys) {
		return "", false
	}
	return p.keys[id-1], true
}

func (p *batchParser) Feed(chunk string) {
	p.buf += chunk
	for len(p.buf) > 0 {
		if p.curID == 0 {
			lt := strings.IndexByte(p.buf, '<')
			if lt < 0 {
				p.buf = ""
				return
			}
			if lt > 0 {
				p.buf = p.buf[lt:]
			}
			gt := strings.IndexByte(p.buf, '>')
			if gt < 0 {
				// Keep buffer if it could still be an opening <u ...> tag.
				if len(p.buf) > 96 {
					p.buf = p.buf[1:]
					continue
				}
				return
			}
			tag := p.buf[1:gt]
			p.buf = p.buf[gt+1:]
			if id, ok := parseOpenUTag(tag); ok {
				p.curID = id
				p.curTxt.Reset()
			}
			continue
		}

		// Inside <u id="N">... : look for closing </u> (case-insensitive).
		if idx := indexCloseUTag(p.buf); idx >= 0 {
			p.curTxt.WriteString(p.buf[:idx])
			p.buf = p.buf[idx+4:]
			p.commitCurrent()
			continue
		}

		// Check if another <u id="M"> started without closing the previous one.
		if idx := indexOpenUTag(p.buf); idx >= 0 {
			p.curTxt.WriteString(p.buf[:idx])
			p.buf = p.buf[idx:]
			p.commitCurrent()
			continue
		}

		// Flush safe prefix while holding back any trailing partial "</u" or "<u".
		safe := len(p.buf)
		if hold := trailingTagPrefix(p.buf); hold > 0 {
			safe -= hold
		}
		if safe <= 0 {
			return
		}
		p.curTxt.WriteString(p.buf[:safe])
		p.buf = p.buf[safe:]
		if p.onPartial != nil {
			if key, ok := p.keyFor(p.curID); ok {
				if s := strings.TrimSpace(p.curTxt.String()); s != "" {
					p.onPartial(key, s)
				}
			}
		}
		return
	}
}

func (p *batchParser) Finish() {
	if p.curID != 0 {
		if len(p.buf) > 0 {
			p.curTxt.WriteString(p.buf)
			p.buf = ""
		}
		p.commitCurrent()
	}
}

func (p *batchParser) commitCurrent() {
	id := p.curID
	p.curID = 0
	text := Clean(p.curTxt.String())
	p.curTxt.Reset()
	if strings.TrimSpace(text) == "" {
		return
	}
	key, ok := p.keyFor(id)
	if !ok {
		return
	}
	if _, exists := p.results[key]; exists {
		return
	}
	p.results[key] = text
	if p.onDone != nil {
		p.onDone(key, text)
	}
}

func parseOpenUTag(tag string) (int, bool) {
	s := strings.TrimSpace(tag)
	if len(s) < 2 {
		return 0, false
	}
	if s[0] != 'u' && s[0] != 'U' {
		return 0, false
	}
	if s[1] != ' ' && s[1] != '\t' && s[1] != '\n' && s[1] != '\r' {
		return 0, false
	}
	low := strings.ToLower(s[1:])
	i := strings.Index(low, "id")
	if i < 0 {
		return 0, false
	}
	rest := strings.TrimSpace(low[i+2:])
	if !strings.HasPrefix(rest, "=") {
		return 0, false
	}
	rest = strings.TrimSpace(rest[1:])
	if len(rest) == 0 {
		return 0, false
	}
	if rest[0] == '"' || rest[0] == '\'' {
		q := rest[0]
		rest = rest[1:]
		if end := strings.IndexByte(rest, q); end >= 0 {
			rest = rest[:end]
		}
	} else {
		end := 0
		for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
			end++
		}
		rest = rest[:end]
	}
	id, err := strconv.Atoi(strings.TrimSpace(rest))
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

func indexCloseUTag(s string) int {
	for i := 0; i+4 <= len(s); i++ {
		if s[i] == '<' && s[i+1] == '/' && (s[i+2] == 'u' || s[i+2] == 'U') && s[i+3] == '>' {
			return i
		}
	}
	return -1
}

func indexOpenUTag(s string) int {
	for i := 0; i < len(s); i++ {
		if s[i] != '<' {
			continue
		}
		if i+2 < len(s) && (s[i+1] == 'u' || s[i+1] == 'U') && (s[i+2] == ' ' || s[i+2] == '\t') {
			gt := strings.IndexByte(s[i:], '>')
			if gt > 0 {
				if _, ok := parseOpenUTag(s[i+1 : i+gt]); ok {
					return i
				}
			}
		}
	}
	return -1
}

func trailingTagPrefix(s string) int {
	// Hold back up to 3 bytes if the tail could be the start of "</u>" or "<u ".
	n := len(s)
	if n == 0 {
		return 0
	}
	maxCheck := min(n, 3)
	for k := maxCheck; k >= 1; k-- {
		tail := s[n-k:]
		if tail[0] != '<' {
			continue
		}
		switch k {
		case 1:
			return 1
		case 2:
			if tail[1] == '/' || tail[1] == 'u' || tail[1] == 'U' {
				return 2
			}
		case 3:
			if (tail[1] == '/' && (tail[2] == 'u' || tail[2] == 'U')) ||
				((tail[1] == 'u' || tail[1] == 'U') && (tail[2] == ' ' || tail[2] == '\t')) {
				return 3
			}
		}
	}
	return 0
}
