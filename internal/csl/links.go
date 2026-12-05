package csl

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

const (
	citeLinkTooltipDefault = "跳转到参考文献"
	bibBacklinkTooltip     = "返回正文引用"
)

// RefBookmarkName returns the deterministic Word bookmark name for a
// bibliography entry corresponding to itemID (<= 40 ASCII chars, starts with a letter).
func RefBookmarkName(itemID string) string {
	return "GT_REF_" + rtfBookmarkHash(itemID)
}

// CiteBookmarkName returns the deterministic Word bookmark name for the
// first in-text citation of itemID (<= 40 ASCII chars, starts with a letter).
func CiteBookmarkName(itemID string) string {
	return "GT_CITE_" + rtfBookmarkHash(itemID)
}

func rtfBookmarkHash(itemID string) string {
	sum := sha256.Sum256([]byte(itemID))
	return hex.EncodeToString(sum[:6])
}

func rtfFieldArgEscape(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		switch {
		case r == '"' || r == '\\' || r == '{' || r == '}' || r == '\r' || r == '\n' || r == '\t':
			b.WriteByte(' ')
		case r > 0x7f:
			if r <= 0xFFFF {
				b.WriteString("\\u")
				b.WriteString(itoa(int(int16(r))))
				b.WriteByte('?')
			} else {
				r1, r2 := utf16EncodeRune(r)
				b.WriteString("\\u")
				b.WriteString(itoa(int(int16(r1))))
				b.WriteString("?\\u")
				b.WriteString(itoa(int(int16(r2))))
				b.WriteByte('?')
			}
		default:
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

func utf16EncodeRune(r rune) (uint16, uint16) {
	r -= 0x10000
	return uint16(0xD800 + (r >> 10)), uint16(0xDC00 + (r & 0x3FF))
}

func rtfExternalHref(anchor, raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = strings.TrimRight(s, ".,;:")
	for _, pair := range [][2]byte{{'(', ')'}, {'[', ']'}, {'{', '}'}} {
		open, closeCh := string(pair[0]), string(pair[1])
		for strings.HasSuffix(s, closeCh) && strings.Count(s, closeCh) > strings.Count(s, open) {
			s = s[:len(s)-1]
		}
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if anchor == "@DOI" {
		low := strings.ToLower(s)
		if strings.HasPrefix(low, "doi:") {
			s = strings.TrimSpace(s[4:])
			low = strings.ToLower(s)
		}
		if !strings.HasPrefix(low, "http://") && !strings.HasPrefix(low, "https://") {
			s = "https://doi.org/" + s
		}
		return s
	}
	low := strings.ToLower(s)
	if strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "mailto:") {
		return s
	}
	return ""
}

func (e *engine) citeLinkTooltip(itemID string) string {
	if it := e.items[itemID]; it != nil {
		if title := strings.TrimSpace(it.fields["title"]); title != "" {
			rs := []rune(title)
			if len(rs) > 60 {
				title = string(rs[:60]) + "…"
			}
			return citeLinkTooltipDefault + ": " + title
		}
	}
	return citeLinkTooltipDefault
}

func (e *engine) attachCiteLink(node *rt, itemID string, st *docState) {
	if !e.linkCitations || e.formatName != "rtf" || node == nil || itemID == "" {
		return
	}
	node.linkTarget = RefBookmarkName(itemID)
	node.linkTooltip = e.citeLinkTooltip(itemID)
	if st != nil && !st.linkedBookmark[itemID] {
		st.linkedBookmark[itemID] = true
		node.linkBookmark = CiteBookmarkName(itemID)
	}
}

func (e *engine) attachHiddenCiteBookmark(node *rt, itemID string, st *docState) {
	if !e.linkCitations || e.formatName != "rtf" || node == nil || itemID == "" || st == nil {
		return
	}
	if !st.linkedBookmark[itemID] {
		st.linkedBookmark[itemID] = true
		node.linkHidden = append(node.linkHidden, CiteBookmarkName(itemID))
	}
}

func (e *engine) attachBibLink(r *rt, itemID string, cited bool) *rt {
	if !e.linkCitations || e.formatName != "rtf" || r == nil || itemID == "" {
		return r
	}
	if r.display != "" {
		r = &rt{kids: []*rt{r}}
	}
	r.linkBookmark = RefBookmarkName(itemID)
	if cited {
		attachBibBacklink(r, CiteBookmarkName(itemID), bibBacklinkTooltip)
	}
	return r
}

func attachBibBacklink(r *rt, target, tooltip string) bool {
	if r == nil || target == "" {
		return false
	}
	if lm := findLeftMargin(r); lm != nil && !rtHasExternalAnchor(lm) {
		lm.linkTarget = target
		lm.linkTooltip = tooltip
		return true
	}
	if !rtHasExternalAnchor(r) {
		r.linkTarget = target
		r.linkTooltip = tooltip
		return true
	}
	return attachLeadingNonAnchor(r, target, tooltip)
}

func findLeftMargin(r *rt) *rt {
	if r == nil {
		return nil
	}
	if r.display == "left-margin" {
		return r
	}
	for _, k := range r.kids {
		if lm := findLeftMargin(k); lm != nil {
			return lm
		}
	}
	return nil
}

func rtHasExternalAnchor(r *rt) bool {
	if r == nil {
		return false
	}
	for _, d := range r.deco {
		if d.name == "@URL" || d.name == "@DOI" {
			return true
		}
	}
	for _, k := range r.kids {
		if rtHasExternalAnchor(k) {
			return true
		}
	}
	return false
}

func attachLeadingNonAnchor(r *rt, target, tooltip string) bool {
	if r == nil || len(r.kids) == 0 {
		return false
	}
	firstAnchorIdx := -1
	nonEmptyCount := 0
	onlyIdx := -1
	for i, k := range r.kids {
		if k == nil || k.empty() {
			continue
		}
		nonEmptyCount++
		onlyIdx = i
		if firstAnchorIdx < 0 && rtHasExternalAnchor(k) {
			firstAnchorIdx = i
		}
	}
	if nonEmptyCount == 0 {
		return false
	}
	if firstAnchorIdx < 0 {
		r.linkTarget = target
		r.linkTooltip = tooltip
		return true
	}
	if nonEmptyCount == 1 {
		return attachLeadingNonAnchor(r.kids[onlyIdx], target, tooltip)
	}
	var leading []*rt
	for i := 0; i < firstAnchorIdx; i++ {
		if r.kids[i] != nil && !r.kids[i].empty() {
			leading = append(leading, r.kids[i])
		}
	}
	if len(leading) == 0 {
		return attachLeadingNonAnchor(r.kids[firstAnchorIdx], target, tooltip)
	}
	wrapped := &rt{
		kids:        leading,
		linkTarget:  target,
		linkTooltip: tooltip,
	}
	next := make([]*rt, 0, 1+len(r.kids)-firstAnchorIdx)
	next = append(next, wrapped)
	next = append(next, r.kids[firstAnchorIdx:]...)
	r.kids = next
	return true
}
