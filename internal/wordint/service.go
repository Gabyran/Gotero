package wordint

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

const (
	serviceQueueSize = 8

	serviceUnsupportedText = "Gotero 暂时还不支持这个功能"
	serviceUnknownText     = "不认识的命令"
	serviceGenericText     = "Gotero 出错了："
	serviceQueueFullText   = "Gotero 的命令队列已满，这条命令被丢弃了"
)

type UnshownError struct{ Err error }

func (e *UnshownError) Error() string { return e.Err.Error() }

func (e *UnshownError) Unwrap() error { return e.Err }

type serviceJob struct {
	agent    string
	command  string
	document string
}

type Service struct {
	deps Deps

	mu     sync.Mutex
	jobs   chan serviceJob
	stop   chan struct{}
	done   chan struct{}
	closed bool
}

func NewService(deps Deps) *Service {
	s := &Service{
		deps: deps,
		jobs: make(chan serviceJob, serviceQueueSize),
		stop: make(chan struct{}),
		done: make(chan struct{}),
	}
	go s.loop()
	return s
}

func (s *Service) Exec(agent, command, document, templateVersion string) {
	job := serviceJob{agent: agent, command: command, document: document}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	select {
	case s.jobs <- job:
		s.mu.Unlock()
		return
	default:
	}
	s.mu.Unlock()
	s.onError(command, errors.New(serviceQueueFullText))
}

func (s *Service) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		<-s.done
		return
	}
	s.closed = true
	close(s.stop)
	s.mu.Unlock()
	<-s.done
}

func (s *Service) loop() {
	defer close(s.done)
	for {
		select {
		case <-s.stop:
			return
		default:
		}
		select {
		case <-s.stop:
			return
		case job := <-s.jobs:
			s.run(job)
		}
	}
}

func (s *Service) run(job serviceJob) {
	ctx := context.Background()
	var doc Document
	err := s.safely(func() error {
		if s.deps.Opener == nil {
			return errors.New("wordint: 缺少文档接口")
		}
		d, err := s.deps.Opener.Open(job.agent, job.document)
		if err != nil {
			return err
		}
		if d == nil {
			return errors.New("wordint: 没有可用的文档")
		}
		doc = d
		return nil
	})
	if err != nil {
		s.onError(job.command, &UnshownError{Err: err})
		return
	}
	defer s.finishDocument(doc)
	session := NewSession(s.deps, doc, job.agent)
	err = s.safely(func() error {
		if err := s.dispatch(ctx, session, job); err != nil {
			return err
		}
		return session.writeDocumentData()
	})
	s.handleError(doc, job.command, err)
}

func (s *Service) safely(fn func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("wordint: panic: %v", r)
		}
	}()
	return fn()
}

func (s *Service) finishDocument(doc Document) {
	_ = s.safely(func() error { return doc.Cleanup() })
	_ = s.safely(func() error { return doc.Complete() })
	_ = s.safely(func() error {
		doc.Close()
		return nil
	})
}

func (s *Service) onError(command string, err error) {
	if s.deps.OnError != nil {
		s.deps.OnError(command, err)
	}
}

func (s *Service) handleError(doc Document, command string, err error) {
	if err == nil {
		return
	}
	if errors.Is(err, ErrUserCancelled) {
		return
	}
	var userErr *UserError
	if errors.As(err, &userErr) {
		if doc == nil || userErr.Text == "" {
			s.onError(command, err)
			return
		}
		if _, alertErr := doc.DisplayAlert(userErr.Text, DialogIconStop, DialogButtonsOK); alertErr != nil {
			s.onError(command, &UnshownError{Err: err})
		}
		return
	}
	if doc != nil {
		if _, alertErr := doc.DisplayAlert(serviceGenericText+err.Error(), DialogIconStop, DialogButtonsOK); alertErr != nil {
			s.onError(command, &UnshownError{Err: err})
			return
		}
	}
	s.onError(command, err)
}

func (s *Service) dispatch(ctx context.Context, session *Session, job serviceJob) error {
	switch job.command {
	case "addCitation":
		return s.cmdAddCitation(ctx, session)
	case "editCitation":
		return s.cmdEditCitation(ctx, session)
	case "addEditCitation":
		return s.cmdAddEditCitation(ctx, session)
	case "addBibliography":
		return s.cmdAddBibliography(ctx, session)
	case "editBibliography":
		return s.cmdEditBibliography(ctx, session)
	case "addEditBibliography":
		return s.cmdAddEditBibliography(ctx, session)
	case "refresh":
		return s.cmdRefresh(ctx, session)
	case "removeCodes":
		return s.cmdRemoveCodes(ctx, session)
	case "setDocPrefs":
		return s.cmdSetDocPrefs(ctx, session)
	case "addNote":
		return s.cmdAddNote(ctx, session)
	case "addAnnotation", "exportDocument", "importDocument", "citationExplorer":
		return &UserError{Text: serviceUnsupportedText}
	}
	return &UserError{Text: serviceUnknownText + "：" + job.command}
}

func (s *Service) cmdAddCitation(ctx context.Context, session *Session) error {
	if _, err := session.Init(ctx, false, false); err != nil {
		return err
	}
	citations, err := session.Cite(ctx, nil)
	if err != nil {
		return err
	}
	return s.finishCitations(ctx, session, citations)
}

func (s *Service) cmdEditCitation(ctx context.Context, session *Session) error {
	if _, err := session.Init(ctx, true, false); err != nil {
		return err
	}
	field, err := session.Doc().CursorInField(session.fieldType())
	if err != nil {
		return err
	}
	if field == nil {
		return &UserError{Text: sessionNotInCitationText}
	}
	return s.cmdAddEditCitationField(ctx, session, field)
}

func (s *Service) cmdAddEditCitation(ctx context.Context, session *Session) error {
	if _, err := session.Init(ctx, false, false); err != nil {
		return err
	}
	field, err := session.Doc().CursorInField(session.fieldType())
	if err != nil {
		return err
	}
	return s.cmdAddEditCitationField(ctx, session, field)
}

func (s *Service) cmdAddEditCitationField(ctx context.Context, session *Session, field Field) error {
	citations, err := session.Cite(ctx, field)
	if err != nil {
		return err
	}
	return s.finishCitations(ctx, session, citations)
}

func (s *Service) finishCitations(ctx context.Context, session *Session, citations []*SessionCitation) error {
	if len(citations) > 0 && session.Data != nil && session.Data.Prefs.DelayUpdates {
		for _, c := range citations {
			if err := session.WriteDelayedCitation(ctx, c); err != nil {
				return err
			}
		}
		return nil
	}
	return session.UpdateDocument(ctx, ForceCitationsFalse, false, false)
}

func (s *Service) citationMode(session *Session) int {
	if session.Data != nil && session.Data.Prefs.DelayUpdates {
		return ForceCitationsRegenerate
	}
	return ForceCitationsFalse
}

func (s *Service) insertBibliography(session *Session) (Field, error) {
	field, err := session.AddField(false)
	if err != nil {
		return nil, err
	}
	code, err := EncodeBibliography(&BibliographyData{})
	if err != nil {
		return nil, err
	}
	if err := field.SetCode(code); err != nil {
		return nil, err
	}
	if err := field.SetText(sessionEmptyBibText, false); err != nil {
		return nil, err
	}
	return field, nil
}

func (s *Service) lastBibliography(session *Session) *SessionBibliography {
	list := session.Bibliographies()
	if len(list) == 0 {
		return nil
	}
	return list[len(list)-1]
}

func (s *Service) editBibliography(ctx context.Context, session *Session, bib *SessionBibliography) error {
	entries, apply, err := session.SetBibliographyEdit(bib)
	if err != nil {
		return err
	}
	if s.deps.Dialogs == nil {
		return ErrNotImplemented
	}
	result, ok, err := s.deps.Dialogs.EditBibliography(ctx, entries)
	if err != nil {
		return err
	}
	if !ok {
		return ErrUserCancelled
	}
	return apply(result)
}

func (s *Service) cmdAddBibliography(ctx context.Context, session *Session) error {
	if _, err := session.Init(ctx, true, false); err != nil {
		return err
	}
	if !session.StyleHasBibliography() {
		return &UserError{Text: sessionNoBibliographyText}
	}
	mode := s.citationMode(session)
	if _, err := s.insertBibliography(session); err != nil {
		return err
	}
	if err := session.UpdateFromDocument(ctx, mode); err != nil {
		return err
	}
	return session.UpdateDocument(ctx, mode, true, false)
}

func (s *Service) cmdEditBibliography(ctx context.Context, session *Session) error {
	if _, err := session.Init(ctx, true, false); err != nil {
		return err
	}
	mode := s.citationMode(session)
	if err := session.UpdateFromDocument(ctx, mode); err != nil {
		return err
	}
	bib := s.lastBibliography(session)
	if bib == nil {
		return &UserError{Text: sessionMustInsertBibliographyText}
	}
	if err := s.editBibliography(ctx, session, bib); err != nil {
		return err
	}
	return session.UpdateDocument(ctx, mode, true, false)
}

func (s *Service) cmdAddEditBibliography(ctx context.Context, session *Session) error {
	if _, err := session.Init(ctx, true, false); err != nil {
		return err
	}
	if !session.StyleHasBibliography() {
		return &UserError{Text: sessionNoBibliographyText}
	}
	mode := s.citationMode(session)
	if err := session.UpdateFromDocument(ctx, mode); err != nil {
		return err
	}
	bib := s.lastBibliography(session)
	if bib == nil {
		if _, err := s.insertBibliography(session); err != nil {
			return err
		}
		if err := session.UpdateFromDocument(ctx, mode); err != nil {
			return err
		}
		bib = s.lastBibliography(session)
		if bib == nil {
			return errors.New("wordint: 参考文献字段没有插入")
		}
	} else if err := s.editBibliography(ctx, session, bib); err != nil {
		return err
	}
	return session.UpdateDocument(ctx, mode, true, false)
}

func (s *Service) cmdRefresh(ctx context.Context, session *Session) error {
	if _, err := session.Init(ctx, true, false); err != nil {
		return err
	}
	if err := session.UpdateFromDocument(ctx, ForceCitationsRegenerate); err != nil {
		return err
	}
	return session.UpdateDocument(ctx, ForceCitationsRegenerate, true, false)
}

func (s *Service) cmdRemoveCodes(ctx context.Context, session *Session) error {
	if _, err := session.Init(ctx, true, false); err != nil {
		return err
	}
	fields, err := session.Fields()
	if err != nil {
		return err
	}
	ok, err := session.DisplayAlert(sessionRemoveCodesText, DialogIconWarning, DialogButtonsOKCancel)
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	for i := len(fields) - 1; i >= 0; i-- {
		if err := fields[i].RemoveCode(); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) cmdSetDocPrefs(ctx context.Context, session *Session) error {
	have, err := session.Init(ctx, false, true)
	if err != nil {
		return err
	}
	if !have {
		_, err := session.SetDocPrefs(ctx)
		return err
	}
	oldStyle := session.Data.Prefs.StyleID
	oldFieldType := session.Data.Prefs.FieldType
	oldNoteType := session.Data.Prefs.NoteType
	oldBidi := session.Data.Prefs.BidirectionalLinks
	if _, err := session.SetDocPrefs(ctx); err != nil {
		return err
	}
	styleChanged := oldStyle != session.Data.Prefs.StyleID
	fieldTypeChanged := oldFieldType != session.Data.Prefs.FieldType
	noteTypeChanged := oldNoteType != session.Data.Prefs.NoteType
	bidiChanged := oldBidi != session.Data.Prefs.BidirectionalLinks
	if session.Data.Prefs.DelayUpdates && !fieldTypeChanged && !noteTypeChanged && !styleChanged && !bidiChanged {
		return nil
	}
	if err := session.UpdateFromDocument(ctx, ForceCitationsResetText); err != nil {
		return err
	}
	return session.UpdateDocument(ctx, ForceCitationsResetText, true, true)
}
