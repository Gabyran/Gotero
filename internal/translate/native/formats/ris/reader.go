package ris

import (
	"regexp"
	"strings"
)

type tagValue struct {
	tag   string
	value string
	raw   string
}

type entry struct {
	pairs []*tagValue
	tags  map[string][]*tagValue
}

func (e *entry) push(tv *tagValue) {
	e.pairs = append(e.pairs, tv)
	e.tags[tv.tag] = append(e.tags[tv.tag], tv)
}

func (e *entry) indexOf(tv *tagValue) int {
	for i, p := range e.pairs {
		if p == tv {
			return i
		}
	}
	return -1
}

func (e *entry) first(tag string) (*tagValue, bool) {
	list, ok := e.tags[tag]
	if !ok || len(list) == 0 {
		return nil, false
	}
	return list[0], true
}

func (e *entry) changeTag(at int, toTags []string) {
	if at < 0 || at >= len(e.pairs) {
		return
	}
	source := e.pairs[at]
	list := e.tags[source.tag]
	for i, p := range list {
		if p == source {
			list = append(list[:i], list[i+1:]...)
			break
		}
	}
	if len(list) == 0 {
		delete(e.tags, source.tag)
	} else {
		e.tags[source.tag] = list
	}
	if len(toTags) == 0 {
		e.pairs = append(e.pairs[:at], e.pairs[at+1:]...)
		return
	}
	source.tag = toTags[0]
	e.tags[source.tag] = append(e.tags[source.tag], source)
	for i := 1; i < len(toTags); i++ {
		dup := &tagValue{tag: toTags[i], value: source.value, raw: source.raw}
		e.pairs = append(e.pairs, nil)
		copy(e.pairs[at+i+1:], e.pairs[at+i:])
		e.pairs[at+i] = dup
		e.tags[dup.tag] = append(e.tags[dup.tag], dup)
	}
}

func (e *entry) changeAllTags(from, to string) {
	if from == "" || to == "" {
		return
	}
	list := e.tags[from]
	if len(list) == 0 {
		return
	}
	for _, tv := range list {
		tv.tag = to
	}
	e.tags[to] = list
	delete(e.tags, from)
}

type lineReader struct {
	lines []string
	at    int
}

func splitInputLines(text string) []string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimSuffix(line, "\r")
	}
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func (r *lineReader) next() (string, bool) {
	if r.at >= len(r.lines) {
		return "", false
	}
	line := r.lines[r.at]
	r.at++
	return line, true
}

var (
	risFormatRe      = regexp.MustCompile(`^([A-Z][A-Z0-9]) {1,2}-(?: (.*))?$`)
	lineSeparatorRe  = regexp.MustCompile("[\\s\\x{2028}\\x{2029}]?[\\x{2028}\\x{2029}]|[\\x{2028}\\x{2029}][\\s]?")
	preserveNewLines = map[string]bool{"KW": true, "L1": true, "L2": true, "L3": true}
	noteLineTags     = map[string]bool{"AB": true, "N1": true, "N2": true, "RN": true}
)

type risReader struct {
	reader  lineReader
	pending []*tagValue
	buffer  []string
	maxLine int
}

func newRISReader(text string) *risReader {
	return &risReader{reader: lineReader{lines: splitInputLines(text)}}
}

func (r *risReader) nextEntry() *entry {
	e := &entry{tags: map[string][]*tagValue{}}
	for {
		var tv *tagValue
		if n := len(r.pending); n > 0 {
			tv = r.pending[n-1]
			r.pending = r.pending[:n-1]
		} else {
			tv = r.getTagValue()
		}
		if tv == nil {
			break
		}
		if tv.tag == "TY" && len(e.pairs) > 0 {
			r.pending = append(r.pending, tv)
			return e
		}
		if tv.tag == "ER" {
			if len(e.pairs) == 0 {
				continue
			}
			return e
		}
		e.push(tv)
	}
	if len(e.pairs) > 0 {
		return e
	}
	return nil
}

func (r *risReader) nextLine() (string, bool) {
	if n := len(r.buffer); n > 0 {
		line := r.buffer[n-1]
		r.buffer = r.buffer[:n-1]
		return line, true
	}
	line, ok := r.reader.next()
	if !ok {
		return "", false
	}
	if strings.ContainsAny(line, "\u2028\u2029") {
		line = lineSeparatorRe.ReplaceAllString(line, " ")
	}
	return line, true
}

func (r *risReader) getTagValue() *tagValue {
	var tv *tagValue
	lastLineLength := 0
	hasLast := true
	for {
		line, ok := r.nextLine()
		if !ok {
			break
		}
		m := risFormatRe.FindStringSubmatch(line)
		if m == nil && tv == nil {
			continue
		}
		if len(line) > r.maxLine {
			r.maxLine = len(line)
		}
		if m != nil && tv != nil {
			r.buffer = append(r.buffer, line)
			return tv
		}
		if m != nil {
			tv = &tagValue{tag: m[1], value: m[2], raw: line}
		} else {
			newLineAdded := false
			cleanLine := strings.TrimSpace(line)
			if noteLineTags[tv.tag] && (r.maxLine > 85 || (hasLast && lastLineLength < 65) || len(cleanLine) == 0) {
				cleanLine = "\n" + cleanLine
				newLineAdded = true
			}
			if !newLineAdded && preserveNewLines[tv.tag] {
				cleanLine = "\n" + cleanLine
				newLineAdded = true
			}
			if !newLineAdded && !strings.HasSuffix(tv.value, " ") {
				cleanLine = " " + cleanLine
			}
			tv.raw += "\n" + line
			tv.value += cleanLine
		}
		lastLineLength = len(line)
		hasLast = true
	}
	return tv
}
