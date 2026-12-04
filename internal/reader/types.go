package reader

import (
	"encoding/json"
	"path"
	"strings"
)

type Library struct {
	Type    string `json:"type,omitempty"`
	ID      int    `json:"id,omitempty"`
	Name    string `json:"name,omitempty"`
	Version int    `json:"version,omitempty"`
}

type Tag struct {
	Tag  string `json:"tag"`
	Type int    `json:"type,omitempty"`
}

type Annotation struct {
	Key     string         `json:"key"`
	Version int            `json:"version"`
	Library Library        `json:"library"`
	Data    AnnotationData `json:"data"`
}

type AnnotationData struct {
	Key                  string          `json:"key"`
	Version              int             `json:"version"`
	ItemType             string          `json:"itemType"`
	ParentItem           string          `json:"parentItem"`
	AnnotationType       string          `json:"annotationType"`
	AnnotationText       string          `json:"annotationText,omitempty"`
	AnnotationComment    string          `json:"annotationComment"`
	AnnotationColor      string          `json:"annotationColor,omitempty"`
	AnnotationPageLabel  string          `json:"annotationPageLabel"`
	AnnotationSortIndex  string          `json:"annotationSortIndex"`
	AnnotationPosition   string          `json:"annotationPosition"`
	AnnotationAuthorName string          `json:"annotationAuthorName,omitempty"`
	AnnotationIsExternal bool            `json:"annotationIsExternal,omitempty"`
	Tags                 []Tag           `json:"tags"`
	Relations            json.RawMessage `json:"relations,omitempty"`
	DateAdded            string          `json:"dateAdded,omitempty"`
	DateModified         string          `json:"dateModified,omitempty"`
	Deleted              bool            `json:"deleted,omitempty"`
}

type Attachment struct {
	Key         string `json:"key"`
	LibraryID   int    `json:"libraryID"`
	LibraryType string `json:"libraryType"`
	Filename    string `json:"filename"`
	ContentType string `json:"contentType"`
	LinkMode    string `json:"linkMode,omitempty"`
	URL         string `json:"url,omitempty"`
}

func (a Attachment) ViewType() string {
	switch strings.ToLower(a.ContentType) {
	case "application/pdf":
		return "pdf"
	case "application/caj", "application/x-caj", "application/vnd.cnki.caj":
		return "caj"
	case "application/epub+zip":
		return "epub"
	case "text/html", "application/xhtml+xml":
		return "snapshot"
	case "application/vnd.openxmlformats-officedocument.wordprocessingml.document", "application/msword":
		return "docx"
	case "text/markdown", "text/x-markdown":
		return "markdown"
	}
	switch strings.ToLower(path.Ext(a.Filename)) {
	case ".pdf":
		return "pdf"
	case ".caj", ".nh", ".kdh":
		return "caj"
	case ".epub":
		return "epub"
	case ".html", ".htm", ".xhtml":
		return "snapshot"
	case ".docx", ".doc":
		return "docx"
	case ".md", ".markdown":
		return "markdown"
	}
	return ""
}
