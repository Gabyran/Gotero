package xpi

import (
	"encoding/json"
	"sort"
	"sync"

	"github.com/dop251/goja"

	"gotero/internal/i18n"
	"gotero/internal/zschema"
)

type Creator struct {
	FirstName   string
	LastName    string
	Name        string
	CreatorType string
	FieldMode   int
}

type Attachment struct {
	LinkMode    string
	ContentType string
	Path        string
	Filename    string
	Hash        string
	MTime       int64
}

type FileInfo struct {
	Path   string
	Exists bool
	Size   int64
	MTime  int64
	Hash   string
}

type ItemRecord struct {
	ID           int64
	Key          string
	LibraryID    int
	ItemType     string
	Version      int
	Deleted      bool
	DateAdded    string
	DateModified string
	ParentID     int64
	ParentKey    string
	Fields       map[string]string
	Tags         []string
	Creators     []Creator
	Notes        []int64
	Attachments  []int64
	Collections  []int64
	Relations    map[string][]string
	Note         string
	Attachment   Attachment
}

type CollectionRecord struct {
	ID        int64
	Key       string
	LibraryID int
	Name      string
	ParentID  int64
	ParentKey string
	Version   int
}

type LibraryRecord struct {
	ID            int
	Type          string
	Name          string
	Editable      bool
	FilesEditable bool
}

type RelationRef struct {
	ItemID    int64
	Predicate string
	Object    string
}

type TagColor struct {
	Name  string
	Color string
}

type ItemQuery struct {
	LibraryID      int
	OnlyTopLevel   bool
	IncludeDeleted bool
	Types          []string
}

type CollectionQuery struct {
	LibraryID int
	ParentID  int64
	HasParent bool
	Key       string
}

type SearchCondition struct {
	Field    string
	Operator string
	Value    string
}

type SearchQuery struct {
	LibraryID  int
	Conditions []SearchCondition
}

type ItemWrite struct {
	ItemType    string
	LibraryID   int
	Fields      map[string]string
	Creators    []Creator
	Tags        []string
	Collections []int64
	ParentID    int64
	Note        string
	Attachment  *Attachment
	DateAdded   string
}

type AttachmentImport struct {
	Path        string
	URL         string
	ParentID    int64
	Collections []int64
	LibraryID   int
	Title       string
	ContentType string
	Link        bool
}

type AnnotationRecord struct {
	ID        int64
	Key       string
	LibraryID int
	ParentID  int64
	ParentKey string
	Type      string
	Author    string
	Text      string
	Comment   string
	Color     string
	Page      string
	Sort      string
	Position  string
	External  bool
	Deleted   bool
}

type LibraryData interface {
	ItemRecord(id int64) (*ItemRecord, bool)
	ItemIDByLibraryAndKey(libraryID int, key string) (int64, bool)
	QueryItemIDs(q ItemQuery) ([]int64, error)
	ItemURI(id int64) (string, error)

	CollectionRecord(id int64) (*CollectionRecord, bool)
	CollectionRecords(q CollectionQuery) ([]*CollectionRecord, error)
	CollectionItemIDs(id int64, recursive, topLevel, includeDeleted bool) ([]int64, error)
	LibraryRecords() ([]LibraryRecord, error)

	RelationSubjects(predicate, object string) ([]int64, error)
	RelationRefs(object string) ([]RelationRef, error)

	TagNames(libraryID int) ([]string, error)
	TagColors() ([]TagColor, error)
	SearchItems(q SearchQuery) ([]int64, error)

	CreateItem(w ItemWrite) (int64, error)
	SetItemCreators(id int64, creators []Creator) error
	SetItemCollections(id int64, collections []int64) error
	SetItemNote(id int64, html string) error
	SetItemRelations(id int64, relations map[string][]string) error
	SetItemType(id int64, itemType string) error
	SetItemParent(id int64, parent int64) error
	SetAttachmentFields(id int64, a Attachment) error
	SetItemDateAdded(id int64, value string) error

	AddToCollection(collID int64, itemIDs []int64) error
	RemoveFromCollection(collID int64, itemIDs []int64) error
	TrashItems(ids []int64) error
	UntrashItems(ids []int64) error
	EraseItems(ids []int64) error
	MergeItems(master int64, others []int64, fields map[string]string) error
	MoveChildItems(from, to int64) error

	CreateCollection(name string, libraryID int, parentID int64) (int64, error)
	UpdateCollection(id int64, name string, parentID int64) error
	EraseCollection(id int64) error

	AnnotationRecord(id int64) (*AnnotationRecord, bool)
	AnnotationRecords(parentID int64, includeTrashed bool) ([]*AnnotationRecord, error)
	SetAnnotationText(id int64, text, comment, color string) error

	RenameTag(oldName, newName string, libraryID int) error
	DeleteTags(names []string, libraryID int) error

	ImportAttachment(a AttachmentImport) (int64, error)
	LinkAttachment(a AttachmentImport) (int64, error)
	LinkURL(a AttachmentImport) (int64, error)
	ConvertLinkedAttachment(id int64) error
	AttachmentFilePath(id int64) (string, error)
	AttachmentFileInfo(id int64) (FileInfo, error)
	StorageDir(libraryID int) string
	StorageDirByKey(libraryID int, key string) string
	TotalFileSize() (int64, error)
	FileBaseName(itemID int64, preferred string) string
	ContentTypeFromFile(path string) string
}

func (p *Plugin) libraryData() LibraryData {
	if p == nil || p.lib == nil {
		return nil
	}
	d, _ := p.lib.(LibraryData)
	return d
}

func (p *Plugin) notifyWritten() {
	if p == nil || p.lib == nil {
		return
	}
	if n, ok := p.lib.(interface{ NotifyWritten() }); ok {
		n.NotifyWritten()
	}
}

func creatorMap(c Creator) map[string]any {
	return map[string]any{
		"firstName":   c.FirstName,
		"lastName":    c.LastName,
		"name":        c.Name,
		"creatorType": c.CreatorType,
		"fieldMode":   c.FieldMode,
	}
}

func attachmentMap(a Attachment) map[string]any {
	return map[string]any{
		"linkMode":    a.LinkMode,
		"contentType": a.ContentType,
		"path":        a.Path,
		"filename":    a.Filename,
		"hash":        a.Hash,
		"mtime":       a.MTime,
	}
}

func idListMap(ids []int64) []any {
	out := make([]any, 0, len(ids))
	for _, id := range ids {
		out = append(out, id)
	}
	return out
}

func itemRecordMap(r *ItemRecord) map[string]any {
	fields := r.Fields
	if fields == nil {
		fields = map[string]string{}
	}
	tags := r.Tags
	if tags == nil {
		tags = []string{}
	}
	creators := make([]any, 0, len(r.Creators))
	for _, c := range r.Creators {
		creators = append(creators, creatorMap(c))
	}
	relations := map[string]any{}
	for pred, objects := range r.Relations {
		relations[pred] = append([]string{}, objects...)
	}
	return map[string]any{
		"ID":           r.ID,
		"Key":          r.Key,
		"LibraryID":    r.LibraryID,
		"ItemType":     r.ItemType,
		"Version":      r.Version,
		"Deleted":      r.Deleted,
		"DateAdded":    r.DateAdded,
		"DateModified": r.DateModified,
		"ParentID":     r.ParentID,
		"ParentKey":    r.ParentKey,
		"Fields":       fields,
		"Tags":         tags,
		"Creators":     creators,
		"Notes":        idListMap(r.Notes),
		"Attachments":  idListMap(r.Attachments),
		"Collections":  idListMap(r.Collections),
		"Relations":    relations,
		"Note":         r.Note,
		"Attachment":   attachmentMap(r.Attachment),
	}
}

func collectionRecordMap(c *CollectionRecord) map[string]any {
	if c == nil {
		return nil
	}
	return map[string]any{
		"ID":        c.ID,
		"Key":       c.Key,
		"LibraryID": c.LibraryID,
		"Name":      c.Name,
		"ParentID":  c.ParentID,
		"ParentKey": c.ParentKey,
		"Version":   c.Version,
	}
}

func collectionRecordMaps(list []*CollectionRecord) []any {
	out := make([]any, 0, len(list))
	for _, c := range list {
		out = append(out, collectionRecordMap(c))
	}
	return out
}

func libraryRecordMaps(list []LibraryRecord) []any {
	out := make([]any, 0, len(list))
	for _, r := range list {
		out = append(out, map[string]any{
			"ID":            r.ID,
			"Type":          r.Type,
			"Name":          r.Name,
			"Editable":      r.Editable,
			"FilesEditable": r.FilesEditable,
		})
	}
	return out
}

func fileInfoMap(f FileInfo) map[string]any {
	return map[string]any{
		"Path":   f.Path,
		"Exists": f.Exists,
		"Size":   f.Size,
		"MTime":  f.MTime,
		"Hash":   f.Hash,
	}
}

func decodeRaw(raw string, v any) error {
	if raw == "" {
		return nil
	}
	return json.Unmarshal([]byte(raw), v)
}

func decodeIntList(raw string) []int64 {
	var out []int64
	if err := decodeRaw(raw, &out); err != nil {
		return nil
	}
	return out
}

func installDataHost(p *Plugin, h *goja.Object) {
	data := func() LibraryData { return p.libraryData() }
	emptyIDs := func() []int64 { return []int64{} }
	emptyMaps := func() []any { return []any{} }

	h.Set("dataHas", func() bool { return data() != nil })
	h.Set("dataSchema", func() map[string]any { return dataSchemaTables() })

	h.Set("dataItem", func(id int64) map[string]any {
		d := data()
		if d == nil {
			return nil
		}
		r, ok := d.ItemRecord(id)
		if !ok || r == nil {
			return nil
		}
		return itemRecordMap(r)
	})

	h.Set("dataItemIDByKey", func(libraryID int64, key string) int64 {
		d := data()
		if d == nil {
			return 0
		}
		id, ok := d.ItemIDByLibraryAndKey(int(libraryID), key)
		if !ok {
			return 0
		}
		return id
	})

	h.Set("dataItemIDs", func(raw string) ([]int64, error) {
		d := data()
		if d == nil {
			return emptyIDs(), nil
		}
		var q ItemQuery
		if err := decodeRaw(raw, &q); err != nil {
			return nil, err
		}
		return d.QueryItemIDs(q)
	})

	h.Set("dataItemURI", func(id int64) (string, error) {
		d := data()
		if d == nil {
			return "", nil
		}
		return d.ItemURI(id)
	})

	h.Set("dataCollection", func(id int64) map[string]any {
		d := data()
		if d == nil {
			return nil
		}
		c, ok := d.CollectionRecord(id)
		if !ok {
			return nil
		}
		return collectionRecordMap(c)
	})

	h.Set("dataCollections", func(raw string) ([]any, error) {
		d := data()
		if d == nil {
			return emptyMaps(), nil
		}
		var q CollectionQuery
		if err := decodeRaw(raw, &q); err != nil {
			return nil, err
		}
		list, err := d.CollectionRecords(q)
		if err != nil {
			return nil, err
		}
		return collectionRecordMaps(list), nil
	})

	h.Set("dataCollectionItems", func(raw string) ([]int64, error) {
		d := data()
		if d == nil {
			return emptyIDs(), nil
		}
		var q struct {
			CollectionID   int64
			Recursive      bool
			TopLevel       bool
			IncludeDeleted bool
		}
		if err := decodeRaw(raw, &q); err != nil {
			return nil, err
		}
		return d.CollectionItemIDs(q.CollectionID, q.Recursive, q.TopLevel, q.IncludeDeleted)
	})

	h.Set("dataLibraries", func() ([]any, error) {
		d := data()
		if d == nil {
			return emptyMaps(), nil
		}
		list, err := d.LibraryRecords()
		if err != nil {
			return nil, err
		}
		return libraryRecordMaps(list), nil
	})

	h.Set("dataRelationSubjects", func(predicate, object string) ([]int64, error) {
		d := data()
		if d == nil {
			return emptyIDs(), nil
		}
		return d.RelationSubjects(predicate, object)
	})

	h.Set("dataRelationRefs", func(object string) ([]any, error) {
		d := data()
		if d == nil {
			return emptyMaps(), nil
		}
		refs, err := d.RelationRefs(object)
		if err != nil {
			return nil, err
		}
		out := make([]any, 0, len(refs))
		for _, r := range refs {
			out = append(out, map[string]any{"Subject": r.ItemID, "Predicate": r.Predicate, "Object": r.Object})
		}
		return out, nil
	})

	h.Set("dataTagNames", func(libraryID int64) ([]string, error) {
		d := data()
		if d == nil {
			return []string{}, nil
		}
		return d.TagNames(int(libraryID))
	})

	h.Set("dataTagColors", func() ([]any, error) {
		d := data()
		if d == nil {
			return emptyMaps(), nil
		}
		list, err := d.TagColors()
		if err != nil {
			return nil, err
		}
		out := make([]any, 0, len(list))
		for _, c := range list {
			out = append(out, map[string]any{"name": c.Name, "color": c.Color})
		}
		return out, nil
	})

	h.Set("dataSearch", func(raw string) ([]int64, error) {
		d := data()
		if d == nil {
			return emptyIDs(), nil
		}
		var q SearchQuery
		if err := decodeRaw(raw, &q); err != nil {
			return nil, err
		}
		return d.SearchItems(q)
	})

	h.Set("dataFilePath", func(id int64) string {
		d := data()
		if d == nil {
			return ""
		}
		path, err := d.AttachmentFilePath(id)
		if err != nil {
			return ""
		}
		return path
	})

	h.Set("dataFileInfo", func(id int64) map[string]any {
		d := data()
		if d == nil {
			return fileInfoMap(FileInfo{})
		}
		info, err := d.AttachmentFileInfo(id)
		if err != nil {
			return fileInfoMap(FileInfo{})
		}
		return fileInfoMap(info)
	})

	h.Set("dataStorageDir", func(libraryID int64) string {
		d := data()
		if d == nil {
			return ""
		}
		return d.StorageDir(int(libraryID))
	})

	h.Set("dataStorageDirByKey", func(libraryID int64, key string) string {
		d := data()
		if d == nil {
			return ""
		}
		return d.StorageDirByKey(int(libraryID), key)
	})

	h.Set("dataTotalFileSize", func() int64 {
		d := data()
		if d == nil {
			return 0
		}
		n, err := d.TotalFileSize()
		if err != nil {
			return 0
		}
		return n
	})

	h.Set("dataFileBaseName", func(id int64, preferred string) string {
		d := data()
		if d == nil {
			return ""
		}
		return d.FileBaseName(id, preferred)
	})

	h.Set("dataContentType", func(path string) string {
		d := data()
		if d == nil {
			return ""
		}
		return d.ContentTypeFromFile(path)
	})

	h.Set("dataCreateItem", func(raw string) (int64, error) {
		d := data()
		if d == nil {
			return 0, nil
		}
		var w ItemWrite
		if err := decodeRaw(raw, &w); err != nil {
			return 0, err
		}
		id, err := d.CreateItem(w)
		if err != nil {
			return 0, err
		}
		p.notifyWritten()
		return id, nil
	})

	h.Set("dataSetCreators", func(id int64, raw string) error {
		d := data()
		if d == nil {
			return nil
		}
		var creators []Creator
		if err := decodeRaw(raw, &creators); err != nil {
			return err
		}
		if err := d.SetItemCreators(id, creators); err != nil {
			return err
		}
		p.notifyWritten()
		return nil
	})

	h.Set("dataSetCollections", func(id int64, raw string) error {
		d := data()
		if d == nil {
			return nil
		}
		if err := d.SetItemCollections(id, decodeIntList(raw)); err != nil {
			return err
		}
		p.notifyWritten()
		return nil
	})

	h.Set("dataSetNote", func(id int64, html string) error {
		d := data()
		if d == nil {
			return nil
		}
		if err := d.SetItemNote(id, html); err != nil {
			return err
		}
		p.notifyWritten()
		return nil
	})

	h.Set("dataSetRelations", func(id int64, raw string) error {
		d := data()
		if d == nil {
			return nil
		}
		var rel map[string][]string
		if err := decodeRaw(raw, &rel); err != nil {
			return err
		}
		if err := d.SetItemRelations(id, rel); err != nil {
			return err
		}
		p.notifyWritten()
		return nil
	})

	h.Set("dataSetType", func(id int64, itemType string) error {
		d := data()
		if d == nil {
			return nil
		}
		if err := d.SetItemType(id, itemType); err != nil {
			return err
		}
		p.notifyWritten()
		return nil
	})

	h.Set("dataSetParent", func(id int64, parent int64) error {
		d := data()
		if d == nil {
			return nil
		}
		if err := d.SetItemParent(id, parent); err != nil {
			return err
		}
		p.notifyWritten()
		return nil
	})

	h.Set("dataSetAttachment", func(id int64, raw string) error {
		d := data()
		if d == nil {
			return nil
		}
		var a Attachment
		if err := decodeRaw(raw, &a); err != nil {
			return err
		}
		if err := d.SetAttachmentFields(id, a); err != nil {
			return err
		}
		p.notifyWritten()
		return nil
	})

	h.Set("dataSetDateAdded", func(id int64, value string) error {
		d := data()
		if d == nil {
			return nil
		}
		if err := d.SetItemDateAdded(id, value); err != nil {
			return err
		}
		p.notifyWritten()
		return nil
	})

	h.Set("dataAddToCollection", func(collID int64, raw string) error {
		d := data()
		if d == nil {
			return nil
		}
		if err := d.AddToCollection(collID, decodeIntList(raw)); err != nil {
			return err
		}
		p.notifyWritten()
		return nil
	})

	h.Set("dataRemoveFromCollection", func(collID int64, raw string) error {
		d := data()
		if d == nil {
			return nil
		}
		if err := d.RemoveFromCollection(collID, decodeIntList(raw)); err != nil {
			return err
		}
		p.notifyWritten()
		return nil
	})

	h.Set("dataTrash", func(raw string) error {
		d := data()
		if d == nil {
			return nil
		}
		if err := d.TrashItems(decodeIntList(raw)); err != nil {
			return err
		}
		p.notifyWritten()
		return nil
	})

	h.Set("dataUntrash", func(raw string) error {
		d := data()
		if d == nil {
			return nil
		}
		if err := d.UntrashItems(decodeIntList(raw)); err != nil {
			return err
		}
		p.notifyWritten()
		return nil
	})

	h.Set("dataAnnotation", func(id int64) map[string]any {
		d := data()
		if d == nil {
			return nil
		}
		rec, ok := d.AnnotationRecord(id)
		if !ok || rec == nil {
			return nil
		}
		return annotationRecordMap(rec)
	})

	h.Set("dataAnnotations", func(raw string) ([]any, error) {
		d := data()
		if d == nil {
			return emptyMaps(), nil
		}
		var q struct {
			ParentID       int64
			IncludeTrashed bool
		}
		if err := decodeRaw(raw, &q); err != nil {
			return nil, err
		}
		list, err := d.AnnotationRecords(q.ParentID, q.IncludeTrashed)
		if err != nil {
			return nil, err
		}
		out := make([]any, 0, len(list))
		for _, rec := range list {
			out = append(out, annotationRecordMap(rec))
		}
		return out, nil
	})

	h.Set("dataSetAnnotation", func(id int64, raw string) error {
		d := data()
		if d == nil {
			return nil
		}
		var w struct {
			AnnotationText    string `json:"annotationText"`
			AnnotationComment string `json:"annotationComment"`
			AnnotationColor   string `json:"annotationColor"`
		}
		if err := decodeRaw(raw, &w); err != nil {
			return err
		}
		if err := d.SetAnnotationText(id, w.AnnotationText, w.AnnotationComment, w.AnnotationColor); err != nil {
			return err
		}
		p.notifyWritten()
		return nil
	})

	h.Set("dataErase", func(raw string) error {
		d := data()
		if d == nil {
			return nil
		}
		if err := d.EraseItems(decodeIntList(raw)); err != nil {
			return err
		}
		p.notifyWritten()
		return nil
	})

	h.Set("dataMerge", func(master int64, raw string, fields string) error {
		d := data()
		if d == nil {
			return nil
		}
		var f map[string]string
		if err := decodeRaw(fields, &f); err != nil {
			return err
		}
		if err := d.MergeItems(master, decodeIntList(raw), f); err != nil {
			return err
		}
		p.notifyWritten()
		return nil
	})

	h.Set("dataMoveChildren", func(from int64, to int64) error {
		d := data()
		if d == nil {
			return nil
		}
		if err := d.MoveChildItems(from, to); err != nil {
			return err
		}
		p.notifyWritten()
		return nil
	})

	h.Set("dataCreateCollection", func(raw string) (map[string]any, error) {
		d := data()
		if d == nil {
			return nil, nil
		}
		var w struct {
			Name      string
			LibraryID int
			ParentID  int64
		}
		if err := decodeRaw(raw, &w); err != nil {
			return nil, err
		}
		id, err := d.CreateCollection(w.Name, w.LibraryID, w.ParentID)
		if err != nil {
			return nil, err
		}
		p.notifyWritten()
		c, ok := d.CollectionRecord(id)
		if !ok {
			return nil, nil
		}
		return collectionRecordMap(c), nil
	})

	h.Set("dataUpdateCollection", func(id int64, raw string) error {
		d := data()
		if d == nil {
			return nil
		}
		var w struct {
			Name     string
			ParentID int64
		}
		if err := decodeRaw(raw, &w); err != nil {
			return err
		}
		if err := d.UpdateCollection(id, w.Name, w.ParentID); err != nil {
			return err
		}
		p.notifyWritten()
		return nil
	})

	h.Set("dataEraseCollection", func(id int64) error {
		d := data()
		if d == nil {
			return nil
		}
		if err := d.EraseCollection(id); err != nil {
			return err
		}
		p.notifyWritten()
		return nil
	})

	h.Set("dataRenameTag", func(oldName, newName string, libraryID int64) error {
		d := data()
		if d == nil {
			return nil
		}
		if err := d.RenameTag(oldName, newName, int(libraryID)); err != nil {
			return err
		}
		p.notifyWritten()
		return nil
	})

	h.Set("dataDeleteTags", func(raw string, libraryID int64) error {
		d := data()
		if d == nil {
			return nil
		}
		var names []string
		if err := decodeRaw(raw, &names); err != nil {
			return err
		}
		if err := d.DeleteTags(names, int(libraryID)); err != nil {
			return err
		}
		p.notifyWritten()
		return nil
	})

	h.Set("dataImportAttachment", func(raw string) (map[string]any, error) {
		return dataAttachmentWrite(p, raw, false, false)
	})

	h.Set("dataLinkAttachment", func(raw string) (map[string]any, error) {
		return dataAttachmentWrite(p, raw, true, false)
	})

	h.Set("dataLinkURL", func(raw string) (map[string]any, error) {
		return dataAttachmentWrite(p, raw, false, true)
	})

	h.Set("dataConvertLinked", func(id int64) error {
		d := data()
		if d == nil {
			return nil
		}
		if err := d.ConvertLinkedAttachment(id); err != nil {
			return err
		}
		p.notifyWritten()
		return nil
	})
}

func annotationRecordMap(a *AnnotationRecord) map[string]any {
	return map[string]any{
		"ID":                   a.ID,
		"Key":                  a.Key,
		"LibraryID":            a.LibraryID,
		"ParentID":             a.ParentID,
		"ParentKey":            a.ParentKey,
		"Deleted":              a.Deleted,
		"annotationType":       a.Type,
		"annotationText":       a.Text,
		"annotationComment":    a.Comment,
		"annotationColor":      a.Color,
		"annotationPageLabel":  a.Page,
		"annotationSortIndex":  a.Sort,
		"annotationPosition":   a.Position,
		"annotationAuthorName": a.Author,
		"annotationIsExternal": a.External,
	}
}

func dataAttachmentWrite(p *Plugin, raw string, link bool, url bool) (map[string]any, error) {
	d := p.libraryData()
	if d == nil {
		return nil, nil
	}
	var a AttachmentImport
	if err := decodeRaw(raw, &a); err != nil {
		return nil, err
	}
	a.Link = link
	var id int64
	var err error
	switch {
	case url:
		id, err = d.LinkURL(a)
	case link:
		id, err = d.LinkAttachment(a)
	default:
		id, err = d.ImportAttachment(a)
	}
	if err != nil {
		return nil, err
	}
	p.notifyWritten()
	r, ok := d.ItemRecord(id)
	if !ok {
		return nil, nil
	}
	return itemRecordMap(r), nil
}

var (
	dataSchemaOnce  sync.Once
	dataSchemaValue map[string]any
	baseFieldGroups map[string][]string
)

func dataSchemaTables() map[string]any {
	dataSchemaOnce.Do(func() { dataSchemaValue = buildDataSchema() })
	return dataSchemaValue
}

func buildDataSchema() map[string]any {
	var raw struct {
		ItemTypes []struct {
			ItemType string `json:"itemType"`
			Fields   []struct {
				Field     string `json:"field"`
				BaseField string `json:"baseField"`
			} `json:"fields"`
			CreatorTypes []struct {
				CreatorType string `json:"creatorType"`
				Primary     bool   `json:"primary"`
			} `json:"creatorTypes"`
		} `json:"itemTypes"`
		Locales map[string]struct {
			ItemTypes    map[string]string `json:"itemTypes"`
			Fields       map[string]string `json:"fields"`
			CreatorTypes map[string]string `json:"creatorTypes"`
		} `json:"locales"`
	}
	if err := json.Unmarshal(zschema.Raw(), &raw); err != nil {
		return map[string]any{"Types": []any{}, "Fields": []any{}, "CreatorTypes": []any{}, "Bases": map[string]any{}}
	}
	loc, ok := raw.Locales[i18n.Current()]
	if !ok {
		loc = raw.Locales["zh-CN"]
	}
	localize := func(m map[string]string, name string) string {
		if v, ok := m[name]; ok && v != "" {
			return v
		}
		return name
	}

	typeNames := make([]string, 0, len(raw.ItemTypes))
	for _, t := range raw.ItemTypes {
		typeNames = append(typeNames, t.ItemType)
	}
	sort.Strings(typeNames)
	typeID := make(map[string]int, len(typeNames))
	for i, name := range typeNames {
		typeID[name] = i + 1
	}

	fieldSet := map[string]bool{}
	for _, t := range raw.ItemTypes {
		for _, f := range t.Fields {
			fieldSet[f.Field] = true
			if f.BaseField != "" {
				fieldSet[f.BaseField] = true
			}
		}
	}
	fieldNames := make([]string, 0, len(fieldSet))
	for name := range fieldSet {
		fieldNames = append(fieldNames, name)
	}
	sort.Strings(fieldNames)
	fieldID := make(map[string]int, len(fieldNames))
	for i, name := range fieldNames {
		fieldID[name] = i + 1
	}

	creatorSet := map[string]bool{}
	for _, t := range raw.ItemTypes {
		for _, c := range t.CreatorTypes {
			creatorSet[c.CreatorType] = true
		}
	}
	creatorNames := make([]string, 0, len(creatorSet))
	for name := range creatorSet {
		creatorNames = append(creatorNames, name)
	}
	sort.Strings(creatorNames)
	creatorID := make(map[string]int, len(creatorNames))
	for i, name := range creatorNames {
		creatorID[name] = i + 1
	}

	baseOf := map[string]string{}
	for _, t := range raw.ItemTypes {
		for _, f := range t.Fields {
			if f.BaseField != "" {
				baseOf[f.Field] = f.BaseField
			}
		}
	}

	types := make([]any, 0, len(raw.ItemTypes))
	bases := map[string]any{}
	for _, t := range raw.ItemTypes {
		fieldIDs := make([]any, 0, len(t.Fields))
		baseMap := map[string]any{}
		for _, f := range t.Fields {
			fieldIDs = append(fieldIDs, fieldID[f.Field])
			if f.BaseField != "" {
				baseMap[f.BaseField] = f.Field
			}
		}
		ctIDs := make([]any, 0, len(t.CreatorTypes))
		primary := 0
		for _, c := range t.CreatorTypes {
			ctIDs = append(ctIDs, creatorID[c.CreatorType])
			if c.Primary {
				primary = creatorID[c.CreatorType]
			}
		}
		if primary == 0 && len(t.CreatorTypes) > 0 {
			primary = creatorID[t.CreatorTypes[0].CreatorType]
		}
		bases[t.ItemType] = baseMap
		types = append(types, map[string]any{
			"id":                   typeID[t.ItemType],
			"name":                 t.ItemType,
			"localized":            localize(loc.ItemTypes, t.ItemType),
			"fieldIDs":             fieldIDs,
			"creatorTypeIDs":       ctIDs,
			"primaryCreatorTypeID": primary,
		})
	}
	sort.Slice(types, func(i, j int) bool {
		return types[i].(map[string]any)["id"].(int) < types[j].(map[string]any)["id"].(int)
	})

	fields := make([]any, 0, len(fieldNames))
	for _, name := range fieldNames {
		base := baseOf[name]
		baseID := 0
		if base != "" {
			baseID = fieldID[base]
		}
		fields = append(fields, map[string]any{
			"id":        fieldID[name],
			"name":      name,
			"localized": localize(loc.Fields, name),
			"base":      base,
			"baseID":    baseID,
		})
	}

	creatorTypes := make([]any, 0, len(creatorNames))
	for _, name := range creatorNames {
		creatorTypes = append(creatorTypes, map[string]any{
			"id":        creatorID[name],
			"name":      name,
			"localized": localize(loc.CreatorTypes, name),
		})
	}

	groups := map[string][]string{}
	for name, base := range baseOf {
		groups[base] = append(groups[base], name)
	}
	baseFieldGroups = groups

	return map[string]any{
		"Types":        types,
		"Fields":       fields,
		"CreatorTypes": creatorTypes,
		"Bases":        bases,
	}
}

func init() {
	registerHostModule(installDataHost)
}
