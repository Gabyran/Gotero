package uri

import "errors"

type ActionKind string

const (
	SelectItem       ActionKind = "select-item"
	SelectCollection ActionKind = "select-collection"
	OpenPDF          ActionKind = "open-pdf"
)

type Action struct {
	Kind          ActionKind
	Scheme        string
	GroupID       string
	Key           string
	Page          int
	AnnotationKey string
}

var errUnimplemented = errors.New("uri: not implemented")

func HasScheme(raw string) bool {
	return false
}

func Parse(raw string) (Action, error) {
	return Action{}, errUnimplemented
}

func FormatSelectItem(key string) string {
	return ""
}

func FormatOpenPDF(key string, page int, annotKey string) string {
	return ""
}
