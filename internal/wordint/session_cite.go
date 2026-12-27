package wordint

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"unicode"
)

const (
	sessionCannotInsertText   = "这里不能插入引文"
	sessionReplaceText        = "这会替换当前的引文，要继续吗"
	sessionInBibliographyText = "光标在参考文献里，请用 Add/Edit Bibliography"
	sessionNotInCitationText  = "光标不在引文里，请把光标放到要编辑的引文上"
	sessionItemNotFoundText   = "这条文献在文库里找不到"

	sessionNoBibliographyText         = "当前样式没有参考文献表，请在文档设置里换一个样式"
	sessionMustInsertBibliographyText = "文档里还没有参考文献表，请先用 Add/Edit Bibliography 插入"
	sessionRemoveCodesText            = "这会删除文档里所有 Gotero 字段的代码，删除后就不能再自动更新了。要继续吗？"
)

func (s *Session) fieldType() string {
	if s.Data != nil && s.Data.Prefs.FieldType != "" {
		return s.Data.Prefs.FieldType
	}
	return FieldTypeField
}

func (s *Session) AddField(note bool) (Field, error) {
	fieldType := s.fieldType()
	ok, err := s.doc.CanInsertField(fieldType)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, &UserError{Text: sessionCannotInsertText}
	}
	field, err := s.doc.CursorInField(fieldType)
	if err != nil {
		return nil, err
	}
	if field != nil {
		ok, err := s.DisplayAlert(sessionReplaceText, DialogIconStop, DialogButtonsOKCancel)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, ErrUserCancelled
		}
	}
	if field == nil {
		noteType := 0
		if note && s.Data != nil {
			noteType = s.Data.Prefs.NoteType
		}
		field, err = s.doc.InsertField(fieldType, noteType)
		if err != nil {
			return nil, err
		}
		if err := field.SetCode("TEMP"); err != nil {
			return nil, err
		}
	}
	if s.fields != nil && s.fieldIndex(field) < 0 {
		s.fields = append(s.fields, field)
	}
	return field, nil
}

func (s *Session) fieldIndex(field Field) int {
	for i, f := range s.fields {
		if f == nil {
			continue
		}
		eq, err := f.Equals(field)
		if err == nil && eq {
			return i
		}
	}
	return -1
}

func (s *Session) Cite(ctx context.Context, field Field) ([]*SessionCitation, error) {
	return s.CiteWithItems(ctx, field, nil)
}

func (s *Session) CiteWithItems(ctx context.Context, field Field, preset []CitationDialogItem) ([]*SessionCitation, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var citation *SessionCitation
	newField := false
	if field == nil {
		added, err := s.AddField(true)
		if err != nil {
			return nil, err
		}
		field = added
		newField = true
		citation = &SessionCitation{Field: field}
	} else {
		code, err := field.Code()
		if err != nil {
			return nil, err
		}
		fc, err := DecodeFieldCode(code)
		if err != nil {
			return nil, err
		}
		switch fc.Kind {
		case FieldBibliography:
			return nil, &UserError{Text: sessionInBibliographyText}
		case FieldCitation:
			citation = &SessionCitation{Field: field, Data: fc.Citation}
		default:
			newField = true
			citation = &SessionCitation{Field: field}
		}
	}
	if citation.Data == nil {
		citation.Data = &CitationData{}
		citation.Data.Properties = CitationProperties{}
	}

	if err := s.UpdateFromDocument(ctx, ForceCitationsFalse); err != nil {
		return nil, err
	}
	index := s.fieldIndex(field)
	if !newField && index >= 0 {
		if cur := s.citationByIndex[index]; cur != nil {
			citation = cur
		}
	}

	items, err := s.citationDialogItems(ctx, citation)
	if err != nil {
		return nil, err
	}
	items = s.mergePresetDialogItems(ctx, items, preset)
	if s.deps.Dialogs == nil {
		return nil, ErrNotImplemented
	}
	res, ok, err := s.deps.Dialogs.Citation(ctx, CitationDialogRequest{Items: items, Editing: !newField})
	if err != nil {
		return nil, err
	}
	if !ok {
		if newField {
			_ = field.Delete()
		}
		return nil, ErrUserCancelled
	}
	if len(res) == 0 {
		if newField {
			_ = field.Delete()
			return nil, ErrUserCancelled
		}
		s.removeCitation(citation, index, field)
		return nil, nil
	}

	data, err := s.citationFromDialog(ctx, citation, res)
	if err != nil {
		if newField {
			_ = field.Delete()
		}
		return nil, err
	}
	if data.CitationID == "" {
		data.CitationID = s.NewCitationID()
	}
	noteIndex, err := field.NoteIndex()
	if err != nil {
		return nil, err
	}
	data.Properties.NoteIndex = noteIndex
	code, err := EncodeCitation(data)
	if err != nil {
		return nil, err
	}
	if err := field.SetCode(code); err != nil {
		return nil, err
	}
	citation.Field = field
	citation.Data = data
	citation.NoteIndex = noteIndex
	s.AddPendingCitation(citation)
	delete(s.removeCode, citation.index)
	delete(s.deleteFields, citation.index)
	return []*SessionCitation{citation}, nil
}

func (s *Session) removeCitation(citation *SessionCitation, index int, field Field) {
	if citation != nil && citation.Data != nil && citation.Data.CitationID != "" {
		delete(s.usedIDs, citation.Data.CitationID)
	}
	if index >= 0 {
		delete(s.citationByIndex, index)
		s.deleteFields[index] = true
		filtered := s.citations[:0]
		for _, c := range s.citations {
			if c != citation && c.index != index {
				filtered = append(filtered, c)
			}
		}
		s.citations = filtered
		return
	}
	if field != nil {
		_ = field.Delete()
	}
}

func (s *Session) mergePresetDialogItems(ctx context.Context, items, preset []CitationDialogItem) []CitationDialogItem {
	for _, add := range preset {
		if add.ItemID != 0 && (add.Title == "" || add.Creators == "" || add.Year == "") {
			if it, err := s.libraryItem(ctx, add.ItemID); err == nil && it != nil {
				if add.Title == "" {
					add.Title = sessionCSLString(it.CSL, "title")
				}
				if add.Creators == "" {
					add.Creators = sessionCSLCreators(it.CSL)
				}
				if add.Year == "" {
					add.Year = sessionCSLYear(it.CSL)
				}
				if add.Container == "" {
					add.Container = sessionCSLString(it.CSL, "container-title")
				}
			}
		}
		dup := false
		for _, ex := range items {
			if ex.Ref == add.Ref && ex.ItemID == add.ItemID && ex.Locator == add.Locator && ex.Label == add.Label &&
				ex.Prefix == add.Prefix && ex.Suffix == add.Suffix && ex.SuppressAuthor == add.SuppressAuthor {
				dup = true
				break
			}
		}
		if !dup {
			items = append(items, add)
		}
	}
	return items
}

func (s *Session) citationFromDialog(ctx context.Context, base *SessionCitation, list []CitationDialogItem) (*CitationData, error) {
	out := &CitationData{}
	if base != nil && base.Data != nil {
		out.CitationID = base.Data.CitationID
		out.Properties = base.Data.Properties
		out.Schema = base.Data.Schema
		out.Extra = sessionCopyMap(base.Data.Extra)
	}
	for _, dialogItem := range list {
		var ci CitationItemData
		if ref := strings.TrimSpace(dialogItem.Ref); ref != "" {
			idx, err := strconv.Atoi(ref)
			if err != nil || base == nil || base.Data == nil || idx < 0 || idx >= len(base.Data.CitationItems) {
				continue
			}
			ci = base.Data.CitationItems[idx]
		} else {
			it, err := s.libraryItem(ctx, dialogItem.ItemID)
			if err != nil {
				return nil, err
			}
			if it == nil {
				return nil, &UserError{Text: sessionItemNotFoundText}
			}
			idStr, idVal := sessionItemKey(it)
			ci = CitationItemData{
				ID:       idVal,
				URIs:     append([]string(nil), it.URIs...),
				ItemData: sessionItemData(it, idVal),
			}
			if idStr != "" {
				s.items[idStr] = &Item{
					ID:   it.ID,
					Key:  it.Key,
					URIs: append([]string(nil), it.URIs...),
					CSL:  sessionCSLWithID(it.CSL, idStr),
				}
			}
		}
		ci.Locator = dialogItem.Locator
		ci.Label = dialogItem.Label
		ci.Prefix = dialogItem.Prefix
		ci.Suffix = dialogItem.Suffix
		ci.SuppressAuthor = dialogItem.SuppressAuthor
		out.CitationItems = append(out.CitationItems, ci)
	}
	return out, nil
}

func (s *Session) libraryItem(ctx context.Context, id int64) (*Item, error) {
	if id == 0 || s.deps.Library == nil {
		return nil, nil
	}
	it, err := s.deps.Library.ItemByID(ctx, id)
	if err != nil && ctx.Err() != nil {
		return nil, err
	}
	return it, nil
}

func (s *Session) citationDialogItems(ctx context.Context, c *SessionCitation) ([]CitationDialogItem, error) {
	if c == nil || c.Data == nil || len(c.Data.CitationItems) == 0 {
		return nil, nil
	}
	out := make([]CitationDialogItem, 0, len(c.Data.CitationItems))
	for i := range c.Data.CitationItems {
		ci := &c.Data.CitationItems[i]
		it, err := s.ResolveItem(ctx, ci)
		if err != nil {
			var missing *MissingItemError
			if errors.As(err, &missing) {
				continue
			}
			return nil, err
		}
		if it == nil {
			continue
		}
		out = append(out, CitationDialogItem{
			Ref:            strconv.Itoa(i),
			ItemID:         it.ID,
			Title:          sessionCSLString(it.CSL, "title"),
			Creators:       sessionCSLCreators(it.CSL),
			Year:           sessionCSLYear(it.CSL),
			Container:      sessionCSLString(it.CSL, "container-title"),
			Locator:        ci.Locator,
			Label:          ci.Label,
			Prefix:         ci.Prefix,
			Suffix:         ci.Suffix,
			SuppressAuthor: ci.SuppressAuthor,
		})
	}
	return out, nil
}

func sessionCSLString(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	str, _ := v.(string)
	return str
}

func sessionCSLYear(m map[string]any) string {
	issued, ok := m["issued"].(map[string]any)
	if !ok {
		return ""
	}
	parts, ok := issued["date-parts"].([]any)
	if !ok || len(parts) == 0 {
		return ""
	}
	first, ok := parts[0].([]any)
	if !ok || len(first) == 0 {
		return ""
	}
	return sessionIDString(first[0])
}

func sessionCSLCreators(m map[string]any) string {
	if m == nil {
		return ""
	}
	raw, ok := m["author"].([]any)
	if !ok {
		return ""
	}
	names := make([]string, 0, len(raw))
	chinese := false
	for _, one := range raw {
		entry, ok := one.(map[string]any)
		if !ok {
			continue
		}
		name := sessionCSLString(entry, "family")
		if name == "" {
			name = sessionCSLString(entry, "literal")
		}
		if name == "" {
			continue
		}
		if sessionHasHan(name) {
			chinese = true
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		return ""
	}
	if chinese {
		if len(names) > 2 {
			return names[0] + names[1] + "等"
		}
		return strings.Join(names, "")
	}
	if len(names) > 2 {
		return names[0] + " et al."
	}
	return strings.Join(names, ", ")
}

func sessionHasHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}
