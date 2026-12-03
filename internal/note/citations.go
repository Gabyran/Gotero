package note

import (
	"bytes"
	"encoding/json"
	"strings"
)

type citationItemURIs struct {
	URIs []string `json:"uris"`
}

func (n *Note) AddCitationItem(itemJSON string) {
	var item citationItemURIs
	if json.Unmarshal([]byte(itemJSON), &item) != nil || len(item.URIs) == 0 {
		return
	}
	var list []json.RawMessage
	if raw, ok := citationItemsValue(n.Attr(citationItemsKey)); ok && strings.TrimSpace(raw) != "" {
		if json.Unmarshal([]byte(raw), &list) != nil {
			list = nil
		}
	}
	parts := make([]string, 0, len(list)+1)
	for _, it := range list {
		var have citationItemURIs
		if json.Unmarshal(it, &have) == nil {
			for _, u := range have.URIs {
				for _, want := range item.URIs {
					if u == want {
						return
					}
				}
			}
		}
		var buf bytes.Buffer
		if json.Compact(&buf, it) == nil {
			parts = append(parts, buf.String())
		}
	}
	var buf bytes.Buffer
	if json.Compact(&buf, []byte(itemJSON)) != nil {
		return
	}
	parts = append(parts, buf.String())
	n.SetAttr(citationItemsKey, escapeURIComp("["+strings.Join(parts, ",")+"]"))
}

const citationItemsKey = "data-citation-items"

func citationItemsValue(s string) (string, bool) {
	if s == "" {
		return "", false
	}
	out, ok := unescapeURIComp(s)
	return out, ok
}

func escapeURIComp(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch {
		case ch >= 'a' && ch <= 'z', ch >= 'A' && ch <= 'Z', ch >= '0' && ch <= '9':
			b.WriteByte(ch)
		case strings.IndexByte("-_.!~*'()", ch) >= 0:
			b.WriteByte(ch)
		default:
			b.WriteByte('%')
			b.WriteByte(hex[ch>>4])
			b.WriteByte(hex[ch&15])
		}
	}
	return b.String()
}

func unescapeURIComp(s string) (string, bool) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '%' {
			b.WriteByte(s[i])
			continue
		}
		if i+2 >= len(s) {
			return "", false
		}
		var v byte
		for _, ch := range []byte{s[i+1], s[i+2]} {
			v <<= 4
			switch {
			case ch >= '0' && ch <= '9':
				v |= ch - '0'
			case ch >= 'a' && ch <= 'f':
				v |= ch - 'a' + 10
			case ch >= 'A' && ch <= 'F':
				v |= ch - 'A' + 10
			default:
				return "", false
			}
		}
		b.WriteByte(v)
		i += 2
	}
	return b.String(), true
}
