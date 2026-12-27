package wordint

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"

	"github.com/egoist/mygo/ui/richtext"
	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"gotero/internal/note"
)

type NoteSegment struct {
	Text     string
	Citation *CitationData
	Label    string
}

func ParseNoteSegments(html string) []NoteSegment {
	if strings.TrimSpace(html) == "" {
		return nil
	}
	parsed := note.Parse(html)
	var out []NoteSegment
	var buf strings.Builder
	flushText := func() {
		if buf.Len() == 0 {
			return
		}
		out = append(out, NoteSegment{Text: buf.String()})
		buf.Reset()
	}

	for pi, p := range parsed.Text.Paragraphs() {
		if pi > 0 && (buf.Len() > 0 || len(out) > 0) {
			buf.WriteByte('\n')
		}
		for _, r := range p.Runs {
			if at, ok := note.AtomOf(r.Attributes.Attachment); ok {
				switch at.Kind {
				case note.AtomCitation:
					if cd, ok := parseNoteCitationAtom(at.HTML); ok {
						flushText()
						out = append(out, NoteSegment{Citation: cd, Label: at.Label})
					} else if at.Label != "" {
						buf.WriteString(at.Label)
					}
				case note.AtomHR:
					if buf.Len() > 0 && !strings.HasSuffix(buf.String(), "\n") {
						buf.WriteByte('\n')
					}
				case note.AtomMath:
					if at.Label != "" {
						buf.WriteString(at.Label)
					} else if at.Latex != "" {
						buf.WriteString(at.Latex)
					}
				}
				continue
			}
			for _, ch := range r.Text {
				switch ch {
				case richtext.CellSeparator:
					buf.WriteByte('\t')
				case richtext.CellLineBreak:
					buf.WriteByte('\n')
				case richtext.ObjectReplacement:
				default:
					buf.WriteRune(ch)
				}
			}
		}
	}
	flushText()
	return out
}

func parseNoteCitationAtom(rawHTML string) (*CitationData, bool) {
	body := &xhtml.Node{Type: xhtml.ElementNode, Data: "body", DataAtom: atom.Body}
	nodes, err := xhtml.ParseFragment(strings.NewReader(rawHTML), body)
	if err != nil {
		return nil, false
	}
	var encoded string
	var walk func(n *xhtml.Node)
	walk = func(n *xhtml.Node) {
		if encoded != "" {
			return
		}
		if n.Type == xhtml.ElementNode {
			for _, a := range n.Attr {
				if a.Key == "data-citation" {
					encoded = a.Val
					return
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	for _, n := range nodes {
		walk(n)
	}
	if strings.TrimSpace(encoded) == "" {
		return nil, false
	}
	decoded := strings.TrimSpace(encoded)
	if !strings.HasPrefix(decoded, "{") {
		if u, err := url.PathUnescape(decoded); err == nil {
			decoded = u
		}
	}
	var cd CitationData
	if err := json.Unmarshal([]byte(decoded), &cd); err != nil {
		return nil, false
	}
	return &cd, true
}

func noteSegmentHTML(text string) string {
	var b strings.Builder
	for _, r := range text {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		case '\n':
			b.WriteString("<br>")
		case '\u00a0':
			b.WriteString("&nbsp;")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (s *Service) cmdAddNote(ctx context.Context, session *Session) error {
	if _, err := session.Init(ctx, false, false); err != nil {
		return err
	}
	selectOrCite := s.deps.SelectNoteOrCite
	if selectOrCite == nil {
		if nc, ok := s.deps.Dialogs.(NoteCiteDialoger); ok {
			selectOrCite = nc.SelectNoteOrCite
		}
	}
	if selectOrCite != nil {
		res, ok, err := selectOrCite(ctx)
		if err != nil {
			return err
		}
		if !ok {
			return ErrUserCancelled
		}
		if res.SwitchToCite {
			if len(res.CiteItems) == 0 {
				return ErrUserCancelled
			}
			field, err := session.Doc().CursorInField(session.fieldType())
			if err != nil {
				return err
			}
			citations, err := session.CiteWithItems(ctx, field, res.CiteItems)
			if err != nil {
				return err
			}
			return s.finishCitations(ctx, session, citations)
		}
		html := res.HTML
		if html == "" {
			if res.NoteID == 0 || s.deps.NoteContent == nil {
				return ErrUserCancelled
			}
			html, err = s.deps.NoteContent(ctx, res.NoteID)
			if err != nil {
				return err
			}
		}
		return session.AddNote(ctx, html)
	}
	if s.deps.SelectNoteDialog == nil || s.deps.NoteContent == nil {
		return ErrNotImplemented
	}
	noteID, ok, err := s.deps.SelectNoteDialog(ctx)
	if err != nil {
		return err
	}
	if !ok || noteID == 0 {
		return ErrUserCancelled
	}
	html, err := s.deps.NoteContent(ctx, noteID)
	if err != nil {
		return err
	}
	return session.AddNote(ctx, html)
}

func (s *Session) AddNote(ctx context.Context, html string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	segs := ParseNoteSegments(html)
	if len(segs) == 0 {
		return nil
	}
	if err := s.UpdateFromDocument(ctx, ForceCitationsFalse); err != nil {
		return err
	}

	var added []*SessionCitation
	for _, seg := range segs {
		if seg.Citation != nil {
			data, ok, err := s.resolveNoteCitation(ctx, seg.Citation)
			if err != nil {
				return err
			}
			if !ok {
				if seg.Label != "" {
					if err := s.doc.InsertText(noteSegmentHTML(seg.Label)); err != nil {
						return err
					}
				}
				continue
			}
			field, err := s.AddField(true)
			if err != nil {
				return err
			}
			data.CitationID = s.NewCitationID()
			noteIndex, err := field.NoteIndex()
			if err != nil {
				return err
			}
			data.Properties.NoteIndex = noteIndex
			code, err := EncodeCitation(data)
			if err != nil {
				return err
			}
			if err := field.SetCode(code); err != nil {
				return err
			}
			sc := &SessionCitation{
				Field:     field,
				Data:      data,
				NoteIndex: noteIndex,
			}
			s.AddPendingCitation(sc)
			delete(s.removeCode, sc.index)
			delete(s.deleteFields, sc.index)
			added = append(added, sc)
			continue
		}
		if seg.Text != "" {
			if err := s.doc.InsertText(noteSegmentHTML(seg.Text)); err != nil {
				return err
			}
		}
	}

	if len(added) == 0 {
		return nil
	}
	if s.Data != nil && s.Data.Prefs.DelayUpdates {
		for _, c := range added {
			if err := s.WriteDelayedCitation(ctx, c); err != nil {
				return err
			}
		}
		return nil
	}
	return s.UpdateDocument(ctx, ForceCitationsFalse, false, false)
}

func (s *Session) resolveNoteCitation(ctx context.Context, src *CitationData) (*CitationData, bool, error) {
	if src == nil || len(src.CitationItems) == 0 {
		return nil, false, nil
	}
	out := &CitationData{
		Properties: src.Properties,
		Schema:     src.Schema,
		Extra:      sessionCopyMap(src.Extra),
	}
	out.Properties.FormattedCitation = ""
	out.Properties.PlainCitation = ""
	out.Properties.Custom = ""
	out.Properties.DontUpdate = false

	for i := range src.CitationItems {
		ci := src.CitationItems[i]
		it, err := s.ResolveItem(ctx, &ci)
		var missing *MissingItemError
		if errors.As(err, &missing) {
			continue
		}
		if err != nil {
			return nil, false, err
		}
		idStr, idVal := sessionItemKey(it)
		ci.ID = idVal
		if len(it.URIs) > 0 && len(ci.URIs) == 0 {
			ci.URIs = append([]string(nil), it.URIs...)
		}
		ci.ItemData = sessionItemData(it, idVal)
		if idStr != "" {
			s.items[idStr] = &Item{
				ID:   it.ID,
				Key:  it.Key,
				URIs: append([]string(nil), it.URIs...),
				CSL:  sessionCSLWithID(it.CSL, idStr),
			}
		}
		out.CitationItems = append(out.CitationItems, ci)
	}
	if len(out.CitationItems) == 0 {
		return nil, false, nil
	}
	return out, true, nil
}
