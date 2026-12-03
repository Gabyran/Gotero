package model

import "time"

type Field struct {
	Name  string
	Value string
}

type Creator struct {
	First string
	Last  string
	Mode  int
	Role  string
}

func (c Creator) Display() string {
	if c.Mode == 1 || c.First == "" {
		return c.Last
	}
	return c.Last + ", " + c.First
}

type Item struct {
	ID           int64
	Key          string
	Library      int
	Type         string
	ParentID     int64
	Version      int
	Synced       int
	Deleted      bool
	DateAdded    time.Time
	DateModified time.Time
	Title        string
	Fields       []Field
	Creators     []Creator
	Tags         []string
	Children     []int64
}

type Note struct {
	ItemID   int64
	ParentID int64
	Title    string
	HTML     string
}

type Annotation struct {
	ItemID   int64
	ParentID int64
	Type     int
	Author   string
	Text     string
	Comment  string
	Color    string
	Page     string
	Sort     string
	Position string
	External int
}

type Attachment struct {
	ItemID      int64
	ParentID    int64
	LinkMode    int
	ContentType string
	Path        string
	SyncState   int
	Hash        string
	ModTime     int64
}

type Collection struct {
	ID       int64
	Key      string
	Library  int
	Name     string
	ParentID int64
	Version  int
	Synced   int
	Items    []int64
}

type SavedSearch struct {
	ID      int64
	Key     string
	Name    string
	Version int
	Synced  int
	Cond    []SearchCondition
}

type SearchCondition struct {
	Condition string
	Operator  string
	Value     string
}

type Relation struct {
	ItemID    int64
	Predicate string
	Object    string
}

type Library struct {
	ID      int64
	Type    string
	Version int
}

type Deleted struct {
	ObjectType string
	ID         int64
	Key        string
	Date       time.Time
}

type Corpus struct {
	Items       []Item
	Notes       []Note
	Annotations []Annotation
	Attachments []Attachment
	Collections []Collection
	SavedSearch []SavedSearch
	Relations   []Relation
	Libraries   []Library
	Deleted     []Deleted
}
