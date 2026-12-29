package bibtex

import (
	"strings"
)

type parser struct {
	runes   []rune
	pos     int
	strings map[string]string
	items   []map[string]any

	keepCitationKeys  bool
	keepUnknownFields bool
}

func newParser(text string) *parser {
	return &parser{runes: []rune(text), strings: map[string]string{}}
}

func (p *parser) read() (rune, bool) {
	if p.pos >= len(p.runes) {
		return 0, false
	}
	r := p.runes[p.pos]
	p.pos++
	return r, true
}

func (p *parser) unread() {
	if p.pos > 0 {
		p.pos--
	}
}

func isTypeChar(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_'
}

func isKeyChar(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-'
}

func isMacroChar(r rune) bool {
	return isTypeChar(r) || r == ':' || r == '.'
}

func (p *parser) parse() {
	var kind strings.Builder
	active := false
	for {
		ch, ok := p.read()
		if !ok {
			break
		}
		if ch == '@' {
			kind.Reset()
			active = true
			continue
		}
		if !active {
			continue
		}
		switch {
		case kind.String() == "comment":
			p.processComment()
			active = false
		case ch == '{':
			p.beginRecord(kind.String(), '}')
		case ch == '(':
			p.beginRecord(kind.String(), ')')
		case isTypeChar(ch):
			kind.WriteRune(ch)
		}
	}
}

func (p *parser) processComment() {
	var b strings.Builder
	for {
		ch, ok := p.read()
		if !ok {
			break
		}
		if ch == '}' {
			break
		}
		b.WriteRune(ch)
	}
}

func (p *parser) beginRecord(kind string, close rune) {
	kind = trimInternal(strings.ToLower(kind))
	var item *convItem
	switch kind {
	case "preamble":
		return
	case "string":
	default:
		zoteroType, ok := bibtex2zoteroTypeMap[kind]
		if !ok {
			return
		}
		item = newConvItem(zoteroType)
		if kind == "mastersthesis" {
			item.set("type", "Master's Thesis")
		}
		if kind == "phdthesis" {
			item.set("type", "PhD Thesis")
		}
	}

	field := ""
	dontRead := false
	var read rune
	for {
		if !dontRead {
			ch, ok := p.read()
			if !ok {
				return
			}
			read = ch
		}
		dontRead = false
		switch {
		case read == '=':
			value, rawValue := p.parseValue()
			if item != nil {
				p.processField(item, strings.ToLower(field), value, rawValue)
			} else if kind == "string" {
				p.strings[strings.ToLower(field)] = value
			}
			field = ""
		case read == ',':
			if item != nil && item.itemID == "" {
				item.itemID = field
			}
			field = ""
		case read == close:
			if item != nil {
				p.finishItem(item)
			}
			return
		case !isSpaceRune(read):
			field += string(read)
		}
	}
}

func (p *parser) parseValue() (string, string) {
	var value, rawValue strings.Builder
	for {
		ch, ok := p.read()
		if !ok {
			break
		}
		for ok && isSpaceRune(ch) {
			ch, ok = p.read()
		}
		if !ok {
			break
		}
		var part, raw string
		if isKeyChar(ch) {
			var name strings.Builder
			name.WriteRune(ch)
			for {
				next, ok := p.read()
				if !ok {
					break
				}
				if !isMacroChar(next) {
					p.unread()
					break
				}
				name.WriteRune(next)
			}
			part = name.String()
			if defined, ok := p.strings[strings.ToLower(part)]; ok {
				part = defined
			}
			raw = part
		} else {
			raw = p.getFieldValue(ch)
			part = unescapeBibTeX(raw)
		}
		value.WriteString(part)
		rawValue.WriteString(raw)
		hashed := false
		for {
			next, ok := p.read()
			if !ok {
				break
			}
			if isSpaceRune(next) {
				continue
			}
			if next == '#' {
				hashed = true
			} else {
				p.unread()
			}
			break
		}
		if !hashed {
			break
		}
	}
	return value.String(), rawValue.String()
}

func (p *parser) getFieldValue(first rune) string {
	var b strings.Builder
	switch first {
	case '{':
		open := 1
		nextAsLiteral := false
		for {
			ch, ok := p.read()
			if !ok {
				break
			}
			if nextAsLiteral {
				b.WriteRune(ch)
				nextAsLiteral = false
				continue
			}
			if ch == '\\' {
				b.WriteRune(ch)
				nextAsLiteral = true
				continue
			}
			if ch == '{' {
				open++
				b.WriteRune(ch)
			} else if ch == '}' {
				open--
				if open == 0 {
					break
				}
				b.WriteRune(ch)
			} else {
				b.WriteRune(ch)
			}
		}
	case '"':
		open := 0
		last := rune(0)
		for {
			ch, ok := p.read()
			if !ok {
				break
			}
			if ch == '{' && last != '\\' {
				open++
				b.WriteRune(ch)
			} else if ch == '}' && last != '\\' {
				open--
				b.WriteRune(ch)
			} else if ch == '"' && open == 0 {
				break
			} else {
				b.WriteRune(ch)
			}
			last = ch
		}
	}
	return b.String()
}

func (p *parser) finishItem(it *convItem) {
	if it.venue != "" {
		it.extra = append(it.extra, Extra{Field: "event-place", Value: it.venue})
	}
	if it.backupLocation != "" {
		if it.kind == "conferencePaper" && it.venue == "" {
			it.extra = append(it.extra, Extra{Field: "event-place", Value: it.backupLocation})
		} else if !it.has("place") {
			it.set("place", it.backupLocation)
		}
	}
	if !it.has("date") {
		if date := dateFieldsToDate(it.get("year"), it.get("month"), it.get("day")); date != "" {
			it.set("date", date)
		}
	}
	delete(it.fields, "year")
	delete(it.fields, "month")
	delete(it.fields, "day")
	if extra := extraFieldsToString(it.extra); extra != "" {
		it.fields["extra"] = extra
	}
	if !it.has("publisher") && it.backupPublisher != "" {
		it.set("publisher", it.backupPublisher)
	}

	if p.keepCitationKeys && it.itemID != "" {
		it.fields["citationKey"] = it.itemID
	}

	item := map[string]any{"itemType": it.kind}
	for name, value := range it.fields {
		item[name] = value
	}
	creators := it.creators
	if creators == nil {
		creators = []any{}
	}
	tags := it.tags
	if tags == nil {
		tags = []any{}
	}
	item["creators"] = creators
	item["tags"] = tags
	if len(it.notes) > 0 {
		item["notes"] = it.notes
	}
	if len(it.attachments) > 0 {
		item["attachments"] = it.attachments
	}
	p.items = append(p.items, item)
}
