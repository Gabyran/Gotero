package wordint

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const (
	sessionNoAction = 0
	sessionUpdate   = 1
	sessionDelete   = 2
)

func (s *Session) Fields() ([]Field, error) {
	if s.fields != nil {
		return append([]Field(nil), s.fields...), nil
	}
	fields, err := s.doc.Fields(s.Data.Prefs.FieldType)
	if err != nil {
		return nil, err
	}
	s.fields = fields
	return append([]Field(nil), s.fields...), nil
}

func (s *Session) UpdateFromDocument(ctx context.Context, forceCitations int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	fields, err := s.Fields()
	if err != nil {
		return err
	}
	s.citations = nil
	s.citationByIndex = map[int]*SessionCitation{}
	s.bibliographies = nil
	s.removeCode = map[int]bool{}
	s.deleteFields = map[int]bool{}
	s.items = map[string]*Item{}
	s.usedIDs = map[string]int{}
	s.bibUncited = nil
	s.bibOmitted = nil
	s.bibCustom = map[string]string{}

	type bibEntry struct {
		field Field
		data  *BibliographyData
	}
	var bibs []bibEntry

	for i, f := range fields {
		code, err := f.Code()
		if err != nil {
			return err
		}
		fc, err := DecodeFieldCode(code)
		if err != nil {
			return err
		}
		switch fc.Kind {
		case FieldTemp:
			s.removeCode[i] = true
		case FieldCitation:
			if fc.Citation == nil {
				s.deleteFields[i] = true
				continue
			}
			noteIndex, err := f.NoteIndex()
			if err != nil {
				return err
			}
			sc := &SessionCitation{Field: f, Data: fc.Citation, NoteIndex: noteIndex, index: i}
			sc.Data.Properties.NoteIndex = noteIndex
			if orig, err := EncodeCitation(sc.Data); err == nil {
				sc.origCode = orig
			}
			action, err := s.loadCitationItems(ctx, sc)
			if err != nil {
				return err
			}
			if action == sessionDelete {
				s.deleteFields[i] = true
				continue
			}
			s.assignCitationID(sc)
			s.citations = append(s.citations, sc)
			s.citationByIndex[i] = sc
		case FieldBibliography:
			text, err := f.Text()
			if err != nil {
				return err
			}
			if strings.TrimSpace(text) == "" {
				s.removeCode[i] = true
				continue
			}
			data := fc.Bibliography
			if data == nil {
				data = &BibliographyData{}
			}
			bibs = append(bibs, bibEntry{field: f, data: data})
		}
	}

	for k, b := range bibs {
		sb := &SessionBibliography{Field: b.field, Data: b.data, index: k}
		if orig, err := EncodeBibliography(b.data); err == nil {
			sb.origCode = orig
		}
		s.bibliographies = append(s.bibliographies, sb)
	}
	if len(s.bibliographies) > 0 {
		if err := s.loadBibliography(ctx); err != nil {
			return err
		}
	}
	s.loaded = true
	return nil
}

func (s *Session) assignCitationID(c *SessionCitation) {
	id := c.Data.CitationID
	dupIndex, dup := s.usedIDs[id]
	needNew := id == "" || (dup && dupIndex != c.index)
	if needNew {
		c.Data.CitationID = s.NewCitationID()
	}
	s.usedIDs[c.Data.CitationID] = c.index
}

func (s *Session) loadCitationItems(ctx context.Context, c *SessionCitation) (int, error) {
	if len(c.Data.CitationItems) == 0 {
		return sessionDelete, nil
	}
	action := sessionNoAction
	for i := range c.Data.CitationItems {
		ci := &c.Data.CitationItems[i]
		it, err := s.ResolveItem(ctx, ci)
		var missing *MissingItemError
		if errors.As(err, &missing) {
			if err := c.Field.Select(); err != nil {
				return sessionNoAction, err
			}
			ok, err := s.handleMissingItem(i, len(c.Data.CitationItems))
			if err != nil {
				return sessionNoAction, err
			}
			if !ok {
				return sessionNoAction, ErrUserCancelled
			}
			return sessionDelete, nil
		}
		if err != nil {
			return sessionNoAction, err
		}
		idStr, idVal := sessionItemKey(it)
		if sessionIDString(ci.ID) != idStr {
			ci.ID = idVal
			action = sessionUpdate
		}
		if len(it.URIs) > 0 && len(ci.URIs) == 0 {
			ci.URIs = append([]string(nil), it.URIs...)
			action = sessionUpdate
		}
		ci.ItemData = sessionItemData(it, idVal)
		action = sessionUpdate
		s.items[idStr] = &Item{
			ID:   it.ID,
			Key:  it.Key,
			URIs: append([]string(nil), it.URIs...),
			CSL:  sessionCSLWithID(it.CSL, idStr),
		}
	}
	return action, nil
}

func (s *Session) handleMissingItem(index, count int) (bool, error) {
	text := sessionMissingItemText
	if count > 1 {
		text = fmt.Sprintf(sessionMissingItemMultipleText, index+1)
	}
	ok, err := s.DisplayAlert(text, DialogIconWarning, DialogButtonsYesNo)
	if err != nil {
		return false, err
	}
	return ok, nil
}

func (s *Session) ResolveItem(ctx context.Context, item *CitationItemData) (*Item, error) {
	if item == nil {
		return nil, &MissingItemError{}
	}
	if s.deps.Library != nil && len(item.URIs) > 0 {
		it, err := s.deps.Library.ItemByURIs(ctx, item.URIs)
		if err != nil && ctx.Err() != nil {
			return nil, err
		}
		if it != nil {
			return it, nil
		}
	}
	for _, u := range item.URIs {
		if it, ok := s.embedded[u]; ok {
			return it, nil
		}
	}
	if id, ok := sessionItemID(item.ID); ok && id != 0 && s.deps.Library != nil {
		it, err := s.deps.Library.ItemByID(ctx, id)
		if err != nil && ctx.Err() != nil {
			return nil, err
		}
		if it != nil {
			return it, nil
		}
	}
	if len(item.ItemData) > 0 {
		s.itemSeq++
		id := "embedded_" + strconv.Itoa(s.itemSeq)
		csl := sessionCopyMap(item.ItemData)
		csl["id"] = id
		it := &Item{URIs: append([]string(nil), item.URIs...), CSL: csl}
		for _, u := range it.URIs {
			s.embedded[u] = it
		}
		return it, nil
	}
	return nil, &MissingItemError{URIs: append([]string(nil), item.URIs...)}
}

func (s *Session) loadBibliography(ctx context.Context) error {
	var data *BibliographyData
	for _, b := range s.bibliographies {
		if b.Data != nil && len(b.Data.Uncited)+len(b.Data.Omitted)+len(b.Data.Custom) > 0 {
			data = b.Data
			break
		}
	}
	if data == nil {
		for _, b := range s.bibliographies {
			if b.Data != nil {
				data = b.Data
				break
			}
		}
	}
	if data == nil {
		return nil
	}
	for _, uris := range data.Uncited {
		if id, ok := s.resolveURIs(ctx, uris); ok {
			s.bibUncited = append(s.bibUncited, id)
		}
	}
	for _, uris := range data.Omitted {
		if id, ok := s.resolveURIs(ctx, uris); ok {
			s.bibOmitted = append(s.bibOmitted, id)
		}
	}
	for _, entry := range data.Custom {
		uris, text := sessionCustomEntry(entry)
		if len(uris) == 0 {
			continue
		}
		if id, ok := s.resolveURIs(ctx, uris); ok {
			s.bibCustom[id] = text
		}
	}
	return nil
}

func (s *Session) resolveURIs(ctx context.Context, uris []string) (string, bool) {
	it, err := s.ResolveItem(ctx, &CitationItemData{URIs: uris})
	if err != nil || it == nil {
		return "", false
	}
	id, _ := sessionItemKey(it)
	if id == "" {
		return "", false
	}
	s.items[id] = &Item{ID: it.ID, Key: it.Key, URIs: it.URIs, CSL: sessionCSLWithID(it.CSL, id)}
	return id, true
}

func sessionItemKey(it *Item) (string, any) {
	if it == nil {
		return "", nil
	}
	if it.ID > 0 {
		return strconv.FormatInt(it.ID, 10), it.ID
	}
	if id, ok := it.CSL["id"].(string); ok && id != "" {
		return id, id
	}
	if id, ok := sessionItemID(it.CSL["id"]); ok && id != 0 {
		return strconv.FormatInt(id, 10), id
	}
	return "", nil
}

func sessionCSLWithID(csl map[string]any, id string) map[string]any {
	out := sessionCopyMap(csl)
	if out == nil {
		out = map[string]any{}
	}
	out["id"] = id
	return out
}

func sessionItemData(it *Item, id any) map[string]any {
	out := sessionCopyMap(it.CSL)
	if out == nil {
		out = map[string]any{}
	}
	out["id"] = id
	return out
}

func sessionCustomEntry(entry []any) ([]string, string) {
	if len(entry) < 2 {
		return nil, ""
	}
	var uris []string
	switch v := entry[0].(type) {
	case []string:
		uris = v
	case []any:
		for _, one := range v {
			if str, ok := one.(string); ok {
				uris = append(uris, str)
			}
		}
	case string:
		uris = []string{v}
	}
	text, _ := entry[1].(string)
	return uris, text
}
