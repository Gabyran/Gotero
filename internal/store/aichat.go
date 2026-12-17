package store

import (
	"fmt"
	"strings"
	"time"
)

type AIConversation struct {
	ID        int64
	Item      int64
	Title     string
	Source    string
	SourceKey string
	Created   int64
	Updated   int64
}

type AIMessage struct {
	ID      int64
	Conv    int64
	Role    string
	Text    string
	Quote   string
	Model   string
	Created int64
}

func (s *Store) AIConversations(item int64) ([]AIConversation, error) {
	r, err := s.Query(`SELECT id, item, title, source, source_key, created, updated FROM ai_conversations WHERE item=? ORDER BY updated DESC, id DESC`, item)
	if err != nil {
		return nil, err
	}
	out := make([]AIConversation, 0, r.Len())
	for r.Next() {
		out = append(out, AIConversation{ID: r.Int("id"), Item: r.Int("item"), Title: r.Str("title"), Source: r.Str("source"), SourceKey: r.Str("source_key"), Created: r.Int("created"), Updated: r.Int("updated")})
	}
	return out, nil
}

func (s *Store) AIMessages(conv int64) ([]AIMessage, error) {
	r, err := s.Query(`SELECT id, conv, role, text, quote, model, created FROM ai_messages WHERE conv=? ORDER BY id`, conv)
	if err != nil {
		return nil, err
	}
	out := make([]AIMessage, 0, r.Len())
	for r.Next() {
		out = append(out, AIMessage{ID: r.Int("id"), Conv: r.Int("conv"), Role: r.Str("role"), Text: r.Str("text"), Quote: r.Str("quote"), Model: r.Str("model"), Created: r.Int("created")})
	}
	return out, nil
}

func (s *Store) insertReturningID(q string, args ...any) (int64, error) {
	s.gen.Add(1)
	r, err := s.Query(q+` RETURNING id`, args...)
	if err != nil {
		return 0, err
	}
	if !r.Next() {
		return 0, fmt.Errorf("store: insert returned no id")
	}
	s.notifyChanges()
	return r.Int("id"), nil
}

func (s *Store) NewAIConversation(item int64, title string) (int64, error) {
	now := time.Now().UnixMilli()
	return s.insertReturningID(`INSERT INTO ai_conversations(item, title, created, updated) VALUES(?,?,?,?)`, item, strings.TrimSpace(title), now, now)
}

func validAIRole(role string) bool { return role == "user" || role == "assistant" }

func (s *Store) AddAIMessage(m AIMessage) (int64, error) {
	if !validAIRole(m.Role) {
		return 0, fmt.Errorf("store: bad ai role %q", m.Role)
	}
	if m.Created == 0 {
		m.Created = time.Now().UnixMilli()
	}
	id, err := s.insertReturningID(`INSERT INTO ai_messages(conv, role, text, quote, model, created) VALUES(?,?,?,?,?,?)`, m.Conv, m.Role, m.Text, m.Quote, m.Model, m.Created)
	if err != nil {
		return 0, err
	}
	return id, s.Exec(`UPDATE ai_conversations SET updated=MAX(updated, ?) WHERE id=?`, m.Created, m.Conv)
}

func (s *Store) UpdateAIMessageText(id int64, text string) error {
	return s.Exec(`UPDATE ai_messages SET text=? WHERE id=?`, text, id)
}

func (s *Store) DeleteAIMessage(id int64) error {
	return s.Exec(`DELETE FROM ai_messages WHERE id=?`, id)
}

func (s *Store) RenameAIConversation(id int64, title string) error {
	return s.Exec(`UPDATE ai_conversations SET title=? WHERE id=?`, strings.TrimSpace(title), id)
}

func (s *Store) DeleteAIConversation(id int64) error {
	return s.Batch([]Stmt{
		{SQL: `DELETE FROM ai_messages WHERE conv=?`, Args: []any{id}},
		{SQL: `DELETE FROM ai_conversations WHERE id=?`, Args: []any{id}},
	})
}

func (s *Store) AllAIConversations() ([]AIConversation, error) {
	r, err := s.Query(`SELECT id, item, title, source, source_key, created, updated FROM ai_conversations ORDER BY id`)
	if err != nil {
		return nil, err
	}
	out := make([]AIConversation, 0, r.Len())
	for r.Next() {
		out = append(out, AIConversation{ID: r.Int("id"), Item: r.Int("item"), Title: r.Str("title"), Source: r.Str("source"), SourceKey: r.Str("source_key"), Created: r.Int("created"), Updated: r.Int("updated")})
	}
	return out, nil
}

func (s *Store) insertAIConversation(c AIConversation, msgs []AIMessage) error {
	id, err := s.insertReturningID(`INSERT INTO ai_conversations(item, title, source, source_key, created, updated) VALUES(?,?,?,?,?,?)`, c.Item, strings.TrimSpace(c.Title), c.Source, c.SourceKey, c.Created, c.Updated)
	if err != nil {
		return err
	}
	stmts := make([]Stmt, 0, len(msgs))
	for _, m := range msgs {
		if !validAIRole(m.Role) {
			continue
		}
		stmts = append(stmts, Stmt{SQL: `INSERT INTO ai_messages(conv, role, text, quote, model, created) VALUES(?,?,?,?,?,?)`, Args: []any{id, m.Role, m.Text, m.Quote, m.Model, m.Created}})
	}
	if err := s.Batch(stmts); err != nil {
		s.Exec(`DELETE FROM ai_conversations WHERE id=?`, id)
		return err
	}
	return nil
}

func (s *Store) aiConversationBySource(source, key string) (int64, bool, error) {
	r, err := s.Query(`SELECT id FROM ai_conversations WHERE source=? AND source_key=?`, source, key)
	if err != nil {
		return 0, false, err
	}
	if !r.Next() {
		return 0, false, nil
	}
	return r.Int("id"), true, nil
}

func (s *Store) ImportAIConversation(source, key string, c AIConversation, msgs []AIMessage) (bool, error) {
	if _, ok, err := s.aiConversationBySource(source, key); err != nil || ok {
		return false, err
	}
	c.Source, c.SourceKey = source, key
	if err := s.insertAIConversation(c, msgs); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Store) RestoreAIConversation(c AIConversation, msgs []AIMessage) error {
	if c.Source != "" {
		if id, ok, err := s.aiConversationBySource(c.Source, c.SourceKey); err != nil {
			return err
		} else if ok {
			if err := s.DeleteAIConversation(id); err != nil {
				return err
			}
		}
	}
	return s.insertAIConversation(c, msgs)
}
