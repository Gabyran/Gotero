package store

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"

	"gotero/internal/itemdata"
	"gotero/internal/reader"
)

var (
	_ reader.LibraryStore    = (*Store)(nil)
	_ reader.AnnotationStore = (*Store)(nil)
	_ reader.ViewStateStore  = (*Store)(nil)
	_ reader.ImageStore      = (*Store)(nil)
)

func (s *Store) Attachment(ctx context.Context, key string) (reader.Attachment, error) {
	r, err := s.Query(`SELECT i.id, i.key, i.library, l.type, a.content_type, a.path, a.link_mode
		FROM items i JOIN attachments a ON a.item=i.id LEFT JOIN libraries l ON l.id=i.library
		WHERE i.key=?`, key)
	if err != nil {
		return reader.Attachment{}, err
	}
	if !r.Next() {
		return reader.Attachment{}, reader.ErrNotFound
	}
	path := r.Str("path")
	name := strings.TrimPrefix(path, "storage:")
	if name == "" {
		name = key
	}
	libType := r.Str("type")
	if libType != "group" {
		libType = "user"
	}
	att := reader.Attachment{
		Key:         r.Str("key"),
		LibraryID:   int(r.Int("library")),
		LibraryType: libType,
		Filename:    name,
		ContentType: r.Str("content_type"),
		LinkMode:    r.Str("link_mode"),
	}
	if n, ok := linkModeNames[att.LinkMode]; ok {
		att.LinkMode = n
	}
	if att.LinkMode == "imported_url" {
		if data, err := s.ItemData(r.Int("id")); err == nil {
			if u, ok := data["url"].(string); ok {
				att.URL = u
			}
		}
	}
	return att, nil
}

func (s *Store) OpenAttachment(ctx context.Context, key string) (io.ReadSeekCloser, error) {
	path, err := s.attachmentPath(key)
	if err != nil {
		return nil, err
	}
	if path == "" {
		return os.Open(s.filePath(key))
	}
	file, err := s.resolveAttachmentFile(key, path)
	if err != nil {
		return nil, err
	}
	if file == "" {
		return nil, s.missingAttachmentFile(path, key)
	}
	f, err := os.Open(file)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, s.missingAttachmentFile(path, file)
		}
		return nil, err
	}
	return f, nil
}

func (s *Store) annotationItemID(key string) (int64, error) {
	r, err := s.Query(`SELECT id FROM items WHERE key=?`, key)
	if err != nil {
		return 0, err
	}
	if r.Next() {
		return r.Int("id"), nil
	}
	return 0, nil
}

func (s *Store) annotationLibrary(key string) (int64, error) {
	r, err := s.Query(`SELECT a.item, i.library FROM attachments a JOIN items i ON i.id=a.item WHERE i.key=?`, key)
	if err != nil {
		return 0, err
	}
	if r.Next() {
		return r.Int("library"), nil
	}
	return 1, nil
}

func (s *Store) Annotation(ctx context.Context, key string) (reader.Annotation, error) {
	id, err := s.annotationItemID(key)
	if err != nil {
		return reader.Annotation{}, err
	}
	if id == 0 {
		return reader.Annotation{}, reader.ErrNotFound
	}
	r, err := s.Query(`SELECT a.item, a.parent, a.type, a.author, a.text, a.comment, a.color, a.page, a.sort, a.position, a.external, i.key, i.version
		FROM annotations a JOIN items i ON i.id=a.item WHERE a.item=?`, id)
	if err != nil {
		return reader.Annotation{}, err
	}
	if !r.Next() {
		return reader.Annotation{}, reader.ErrNotFound
	}
	parentKey, err := s.itemKey(r.Int("parent"))
	if err != nil {
		return reader.Annotation{}, err
	}
	return reader.Annotation{
		Key:     key,
		Version: int(r.Int("version")),
		Data: reader.AnnotationData{
			Key: key, Version: int(r.Int("version")), ItemType: "annotation", ParentItem: parentKey,
			AnnotationType:       itemdata.AnnotationTypeName(int(r.Int("type"))),
			AnnotationText:       r.Str("text"),
			AnnotationComment:    r.Str("comment"),
			AnnotationColor:      r.Str("color"),
			AnnotationPageLabel:  r.Str("page"),
			AnnotationSortIndex:  r.Str("sort"),
			AnnotationPosition:   r.Str("position"),
			AnnotationAuthorName: r.Str("author"),
			AnnotationIsExternal: r.Int("external") != 0,
			Tags:                 s.annotationTags(id),
		},
	}, nil
}

func (s *Store) annotationTags(id int64) []reader.Tag {
	r, err := s.Query(`SELECT name FROM tags WHERE item=? ORDER BY name`, id)
	if err != nil {
		return nil
	}
	var out []reader.Tag
	for r.Next() {
		out = append(out, reader.Tag{Tag: r.Str("name")})
	}
	return out
}

func (s *Store) Annotations(ctx context.Context, attachmentKey string) ([]reader.Annotation, error) {
	r, err := s.Query(`SELECT a.item, i.key FROM annotations a JOIN items i ON i.id=a.item JOIN items p ON p.id=a.parent
		WHERE p.key=? AND i.deleted=0 ORDER BY a.sort`, attachmentKey)
	if err != nil {
		return nil, err
	}
	var keys []string
	for r.Next() {
		keys = append(keys, r.Str("key"))
	}
	out := make([]reader.Annotation, 0, len(keys))
	for _, key := range keys {
		a, err := s.Annotation(ctx, key)
		if err != nil {
			continue
		}
		out = append(out, a)
	}
	return out, nil
}

func (s *Store) SaveAnnotation(ctx context.Context, a reader.Annotation) error {
	parentID, err := s.annotationItemID(a.Data.ParentItem)
	if err != nil {
		return err
	}
	if parentID == 0 {
		return reader.ErrNotFound
	}
	lib, err := s.annotationLibrary(a.Data.ParentItem)
	if err != nil {
		return err
	}
	id, err := s.annotationItemID(a.Key)
	if err != nil {
		return err
	}
	position := a.Data.AnnotationPosition
	if position == "" || !json.Valid([]byte(position)) {
		position = `{"pageIndex":0,"rects":[]}`
	}
	if id == 0 {
		if err := s.Exec(`INSERT INTO items(key, library, type, parent, parent_key, version, synced, deleted, added, modified, title, creators_sort, date, listable) VALUES(?,?,?,?,?,?,0,0,?,?,?,?,?,0)`,
			a.Key, lib, "annotation", parentID, a.Data.ParentItem, a.Version, a.Data.DateAdded, a.Data.DateModified, a.Data.AnnotationText, "", ""); err != nil {
			return err
		}
		if id, err = s.annotationItemID(a.Key); err != nil {
			return err
		}
	} else {
		if err := s.Exec(`UPDATE items SET parent=?, parent_key=?, version=?, modified=?, deleted=0, synced=0 WHERE id=?`,
			parentID, a.Data.ParentItem, a.Version, a.Data.DateModified, id); err != nil {
			return err
		}
	}
	if err := s.Exec(`INSERT OR REPLACE INTO annotations(item, parent, type, author, text, comment, color, page, sort, position, external) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		id, parentID, itemdata.AnnotationTypeCode(a.Data.AnnotationType), a.Data.AnnotationAuthorName, a.Data.AnnotationText,
		a.Data.AnnotationComment, a.Data.AnnotationColor, a.Data.AnnotationPageLabel, a.Data.AnnotationSortIndex, position,
		boolInt(a.Data.AnnotationIsExternal)); err != nil {
		return err
	}
	if err := s.Exec(`DELETE FROM tags WHERE item=?`, id); err != nil {
		return err
	}
	for _, t := range a.Data.Tags {
		if err := s.Exec(`INSERT OR REPLACE INTO tags(item, name, type) VALUES(?,?,?)`, id, t.Tag, t.Type); err != nil {
			return err
		}
	}
	return s.rebuildSearch(parentID)
}

func (s *Store) DeleteAnnotation(ctx context.Context, key string) error {
	id, err := s.annotationItemID(key)
	if err != nil {
		return err
	}
	if id == 0 {
		return reader.ErrNotFound
	}
	for _, q := range []string{
		`DELETE FROM annotations WHERE item=?`,
		`DELETE FROM tags WHERE item=?`,
		`DELETE FROM annotation_image WHERE item=?`,
		`DELETE FROM annotation_merge WHERE item=?`,
		`DELETE FROM search WHERE rowid=?`,
		`DELETE FROM bodies WHERE item=?`,
		`DELETE FROM items WHERE id=?`,
	} {
		if err := s.Exec(q, id); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) ViewState(ctx context.Context, attachmentKey string) (json.RawMessage, error) {
	id, err := s.annotationItemID(attachmentKey)
	if err != nil {
		return nil, err
	}
	r, err := s.Query(`SELECT state FROM view_state WHERE item=?`, id)
	if err != nil {
		return nil, err
	}
	if !r.Next() {
		return nil, reader.ErrNotFound
	}
	return json.RawMessage(r.Str("state")), nil
}

func (s *Store) SaveViewState(ctx context.Context, attachmentKey string, state json.RawMessage) error {
	id, err := s.annotationItemID(attachmentKey)
	if err != nil {
		return err
	}
	if id == 0 {
		return reader.ErrNotFound
	}
	return s.Exec(`INSERT OR REPLACE INTO view_state(item, state) VALUES(?,?)`, id, string(state))
}

func (s *Store) AnnotationImage(ctx context.Context, key string) ([]byte, error) {
	id, err := s.annotationItemID(key)
	if err != nil {
		return nil, err
	}
	r, err := s.Query(`SELECT png FROM annotation_image WHERE item=?`, id)
	if err != nil {
		return nil, err
	}
	if !r.Next() {
		return nil, reader.ErrNotFound
	}
	return []byte(r.Str("png")), nil
}

func (s *Store) SaveAnnotationImage(ctx context.Context, key string, png []byte) error {
	id, err := s.annotationItemID(key)
	if err != nil {
		return err
	}
	if id == 0 {
		return reader.ErrNotFound
	}
	return s.Exec(`INSERT OR REPLACE INTO annotation_image(item, png) VALUES(?,?)`, id, png)
}

func (s *Store) itemKey(id int64) (string, error) {
	r, err := s.Query(`SELECT key FROM items WHERE id=?`, id)
	if err != nil {
		return "", err
	}
	if r.Next() {
		return r.Str("key"), nil
	}
	return "", nil
}
