package uri

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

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

func HasScheme(raw string) bool {
	low := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(low, "gotero://") || strings.HasPrefix(low, "zotero://")
}

func Parse(raw string) (Action, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return Action{}, errors.New("uri: empty input")
	}
	if strings.Contains(s, "\\") {
		return Action{}, errors.New("uri: invalid backslash in path")
	}
	sep := strings.Index(s, "://")
	if sep <= 0 {
		return Action{}, errors.New("uri: missing scheme separator")
	}
	scheme := strings.ToLower(s[:sep])
	if scheme != "gotero" && scheme != "zotero" {
		return Action{}, fmt.Errorf("uri: unsupported scheme %q", scheme)
	}
	u, err := url.Parse(s)
	if err != nil {
		return Action{}, fmt.Errorf("uri: invalid url: %w", err)
	}
	if u.User != nil || u.Port() != "" {
		return Action{}, errors.New("uri: unexpected authority component")
	}
	actionHost := strings.ToLower(u.Host)
	if actionHost == "" {
		return Action{}, errors.New("uri: missing action")
	}
	escPath := strings.ToLower(u.EscapedPath())
	if strings.Contains(escPath, "%2f") || strings.Contains(escPath, "%5c") {
		return Action{}, errors.New("uri: encoded separator not allowed")
	}
	trimmedPath := strings.TrimPrefix(u.Path, "/")
	if trimmedPath == "" {
		return Action{}, errors.New("uri: empty path")
	}
	segs := strings.Split(trimmedPath, "/")
	for _, seg := range segs {
		if seg == "" || seg == "." || seg == ".." {
			return Action{}, errors.New("uri: invalid path segment")
		}
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return Action{}, fmt.Errorf("uri: invalid query: %w", err)
	}

	out := Action{Scheme: scheme}
	switch actionHost {
	case "select":
		if err := parseSelectPath(&out, segs); err != nil {
			return Action{}, err
		}
	case "open-pdf":
		if err := parseOpenPDFPath(&out, segs, query); err != nil {
			return Action{}, err
		}
	default:
		return Action{}, fmt.Errorf("uri: unknown action %q", actionHost)
	}
	if !isValidKey(out.Key) {
		return Action{}, fmt.Errorf("uri: invalid key %q", out.Key)
	}
	if out.GroupID != "" && !isDigits(out.GroupID) {
		return Action{}, fmt.Errorf("uri: invalid group id %q", out.GroupID)
	}
	return out, nil
}

func parseSelectPath(out *Action, segs []string) error {
	switch len(segs) {
	case 2:
		switch strings.ToLower(segs[0]) {
		case "items":
			out.Kind = SelectItem
			out.Key = segs[1]
			return nil
		case "collections":
			out.Kind = SelectCollection
			out.Key = segs[1]
			return nil
		}
	case 3:
		if strings.EqualFold(segs[0], "library") {
			switch strings.ToLower(segs[1]) {
			case "items":
				out.Kind = SelectItem
				out.Key = segs[2]
				return nil
			case "collections":
				out.Kind = SelectCollection
				out.Key = segs[2]
				return nil
			}
		}
	case 4:
		if strings.EqualFold(segs[0], "groups") {
			out.GroupID = segs[1]
			switch strings.ToLower(segs[2]) {
			case "items":
				out.Kind = SelectItem
				out.Key = segs[3]
				return nil
			case "collections":
				out.Kind = SelectCollection
				out.Key = segs[3]
				return nil
			}
		}
	}
	return errors.New("uri: invalid select path")
}

func parseOpenPDFPath(out *Action, segs []string, query url.Values) error {
	switch len(segs) {
	case 2:
		if strings.EqualFold(segs[0], "items") {
			out.Kind = OpenPDF
			out.Key = segs[1]
		}
	case 3:
		if strings.EqualFold(segs[0], "library") && strings.EqualFold(segs[1], "items") {
			out.Kind = OpenPDF
			out.Key = segs[2]
		}
	case 4:
		if strings.EqualFold(segs[0], "groups") && strings.EqualFold(segs[2], "items") {
			out.Kind = OpenPDF
			out.GroupID = segs[1]
			out.Key = segs[3]
		}
	}
	if out.Kind != OpenPDF {
		return errors.New("uri: invalid open-pdf path")
	}
	if query.Has("page") {
		p, err := strconv.Atoi(query.Get("page"))
		if err != nil || p < 1 {
			return fmt.Errorf("uri: invalid page %q", query.Get("page"))
		}
		out.Page = p
	}
	if query.Has("annotation") {
		ak := query.Get("annotation")
		if !isValidKey(ak) {
			return fmt.Errorf("uri: invalid annotation key %q", ak)
		}
		out.AnnotationKey = ak
	}
	return nil
}

func FormatSelectItem(key string) string {
	if !isValidKey(key) {
		return ""
	}
	return "gotero://select/library/items/" + key
}

func FormatOpenPDF(key string, page int, annotKey string) string {
	if !isValidKey(key) {
		return ""
	}
	if annotKey != "" && !isValidKey(annotKey) {
		return ""
	}
	base := "gotero://open-pdf/library/items/" + key
	q := url.Values{}
	if page >= 1 {
		q.Set("page", strconv.Itoa(page))
	}
	if annotKey != "" {
		q.Set("annotation", annotKey)
	}
	if enc := q.Encode(); enc != "" {
		return base + "?" + enc
	}
	return base
}

func isValidKey(key string) bool {
	if key == "" || len(key) > 128 {
		return false
	}
	for i := 0; i < len(key); i++ {
		c := key[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			continue
		}
		return false
	}
	return true
}

func isDigits(s string) bool {
	if s == "" || len(s) > 32 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
