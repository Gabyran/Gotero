package wordint

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const (
	ForceCitationsFalse      = 0
	ForceCitationsRegenerate = 1
	ForceCitationsResetText  = 2
)

const (
	DialogIconStop    = 0
	DialogIconWarning = 1
	DialogIconCaution = 2
)

const (
	DialogButtonsOK          = 0
	DialogButtonsOKCancel    = 1
	DialogButtonsYesNo       = 2
	DialogButtonsYesNoCancel = 3
)

const (
	sessionDelayedStyle            = "\\uldash"
	sessionDelayedClear            = "\\ulclear"
	sessionRandomAlphabet          = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	sessionMustInsertText          = "此命令只能用于含有 Gotero 引文的文档。请先在文档中插入一条引文后再试。"
	sessionMissingItemText         = "这条引文对应的文献在文库里找不到，要从文档删除这条引文吗？"
	sessionMissingItemMultipleText = "这条引文里第 %d 条文献在文库里找不到，要从文档删除这条引文吗？"
	sessionChangedText             = "这条引文在上次更新之后被手动修改过。\n\n是否保留你的修改？\n\n原内容：%s\n当前内容：%s"
	sessionEmptyBibText            = "{Bibliography}"
)

var ErrUserCancelled = errors.New("wordint: 用户取消")

type UserError struct{ Text string }

func (e *UserError) Error() string { return e.Text }

type MissingItemError struct{ URIs []string }

func (e *MissingItemError) Error() string {
	return "wordint: 文献不在文库里：" + strings.Join(e.URIs, ", ")
}

type Session struct {
	Data *DocumentData

	deps      Deps
	doc       Document
	agent     string
	sessionID string

	fields          []Field
	citations       []*SessionCitation
	citationByIndex map[int]*SessionCitation
	bibliographies  []*SessionBibliography
	removeCode      map[int]bool
	deleteFields    map[int]bool

	items    map[string]*Item
	usedIDs  map[string]int
	embedded map[string]*Item
	itemSeq  int

	bibUncited []string
	bibOmitted []string
	bibCustom  map[string]string

	styleClass string
	hasBib     bool
	loaded     bool
}

type SessionCitation struct {
	Field     Field
	Data      *CitationData
	NoteIndex int

	index    int
	origCode string
}

type SessionBibliography struct {
	Field Field
	Data  *BibliographyData

	index    int
	origCode string
}

func NewSession(deps Deps, doc Document, agent string) *Session {
	s := &Session{
		Data:            &DocumentData{Version: 4},
		deps:            deps,
		doc:             doc,
		agent:           agent,
		sessionID:       sessionRandomID(8),
		citationByIndex: map[int]*SessionCitation{},
		removeCode:      map[int]bool{},
		deleteFields:    map[int]bool{},
		items:           map[string]*Item{},
		usedIDs:         map[string]int{},
		embedded:        map[string]*Item{},
		bibCustom:       map[string]string{},
	}
	return s
}

func (s *Session) Doc() Document { return s.doc }

func (s *Session) Init(ctx context.Context, require, dontRunSetDocPrefs bool) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	raw, err := s.doc.DocumentData()
	if err != nil {
		return false, err
	}
	data, err := ParseDocumentData(raw)
	if err != nil {
		return false, err
	}
	data.SessionID = s.sessionID
	s.Data = data

	if require {
		haveFields := false
		types := []string{FieldTypeField, FieldTypeBookmark}
		if data.Prefs.FieldType != "" {
			types = []string{data.Prefs.FieldType}
		}
		for _, ft := range types {
			fields, err := s.doc.Fields(ft)
			if err != nil {
				return false, err
			}
			if len(fields) > 0 {
				haveFields = true
				break
			}
		}
		if !haveFields {
			return false, &UserError{Text: sessionMustInsertText}
		}
	}

	if data.Prefs.StyleID == "" {
		if dontRunSetDocPrefs {
			return false, nil
		}
		if _, err := s.SetDocPrefs(ctx); err != nil {
			return false, err
		}
	}

	if s.deps.Renderer != nil && s.Data.Prefs.StyleID != "" {
		info, err := s.deps.Renderer.StyleInfo(ctx, s.Data.Prefs.StyleID, s.Data.Prefs.Locale)
		if err == nil {
			s.styleClass = info.Class
			s.hasBib = info.HasBibliography
		}
	}
	return true, nil
}

func (s *Session) DisplayAlert(text string, icon, buttons int) (bool, error) {
	res, err := s.doc.DisplayAlert(text, icon, buttons)
	if err != nil {
		return false, err
	}
	return res == 0, nil
}

func (s *Session) NewCitationID() string {
	for {
		id := sessionRandomID(8)
		if _, ok := s.usedIDs[id]; !ok {
			return id
		}
	}
}

func (s *Session) StyleHasBibliography() bool { return s.hasBib }

func (s *Session) IsNoteStyle() bool { return s.styleClass == "note" }

func (s *Session) Citations() []*SessionCitation {
	return append([]*SessionCitation(nil), s.citations...)
}

func (s *Session) Bibliographies() []*SessionBibliography {
	return append([]*SessionBibliography(nil), s.bibliographies...)
}

func (s *Session) AddPendingCitation(c *SessionCitation) {
	if c == nil {
		return
	}
	idx := -1
	for i, f := range s.fields {
		eq, err := f.Equals(c.Field)
		if err == nil && eq {
			idx = i
			break
		}
	}
	if idx < 0 {
		c.index = len(s.fields)
		s.citations = append(s.citations, c)
		if s.citationByIndex == nil {
			s.citationByIndex = map[int]*SessionCitation{}
		}
		s.citationByIndex[c.index] = c
	} else {
		pos := len(s.citations)
		for i, ex := range s.citations {
			if ex.index >= idx {
				pos = i
				break
			}
		}
		c.index = idx
		s.citations = append(s.citations, nil)
		copy(s.citations[pos+1:], s.citations[pos:])
		s.citations[pos] = c
		if s.citationByIndex == nil {
			s.citationByIndex = map[int]*SessionCitation{}
		}
		s.citationByIndex[idx] = c
	}
	if id := c.Data.CitationID; id != "" {
		s.usedIDs[id] = c.index
	}
}

func sessionRandomID(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return strings.Repeat("a", n)
	}
	out := make([]byte, n)
	for i, v := range b {
		out[i] = sessionRandomAlphabet[int(v)%len(sessionRandomAlphabet)]
	}
	return string(out)
}

func sessionCopyMap(src map[string]any) map[string]any {
	if src == nil {
		return nil
	}
	out := make(map[string]any, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

func sessionItemID(v any) (int64, bool) {
	switch v := v.(type) {
	case json.Number:
		n, err := v.Int64()
		return n, err == nil
	case float64:
		return int64(v), true
	case int64:
		return v, true
	case int:
		return int64(v), true
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		return n, err == nil
	}
	return 0, false
}

func sessionIDString(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case string:
		return v
	case json.Number:
		return v.String()
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case int64:
		return strconv.FormatInt(v, 10)
	case int:
		return strconv.Itoa(v)
	}
	return fmt.Sprint(v)
}

func sessionParamString(params map[string]any, name string) string {
	if params == nil {
		return ""
	}
	v, ok := params[name]
	if !ok || v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func sessionParamFloat(params map[string]any, name string) float64 {
	if params == nil {
		return 0
	}
	switch v := params[name].(type) {
	case float64:
		return v
	case int:
		return float64(v)
	case int64:
		return float64(v)
	case json.Number:
		f, err := v.Float64()
		if err == nil {
			return f
		}
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err == nil {
			return f
		}
	}
	return 0
}
