package store

import "strings"

type FileType struct {
	ID   string
	Name string
}

var FileTypes = []FileType{
	{"1", "webpage"}, {"2", "image"}, {"3", "pdf"}, {"4", "audio"},
	{"5", "video"}, {"6", "document"}, {"7", "presentation"}, {"8", "ebook"},
}

func FileTypeID(contentType string) string {
	ct := strings.ToLower(strings.TrimSpace(contentType))
	if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = strings.TrimSpace(ct[:i])
	}
	switch {
	case ct == "":
		return ""
	case ct == "text/html" || ct == "application/xhtml+xml":
		return "1"
	case strings.HasPrefix(ct, "image/"), ct == "application/vnd.oasis.opendocument.graphics", ct == "application/vnd.oasis.opendocument.image":
		return "2"
	case ct == "application/pdf":
		return "3"
	case strings.HasPrefix(ct, "audio/"), ct == "x-pn-realaudio", ct == "application/ogg", ct == "application/x-killustrator":
		return "4"
	case strings.HasPrefix(ct, "video/"), ct == "application/x-shockwave-flash":
		return "5"
	case strings.Contains(ct, "powerpoint"), strings.Contains(ct, "presentation"), ct == "application/x-kpresenter":
		return "7"
	case ct == "application/epub+zip":
		return "8"
	case strings.HasPrefix(ct, "text/"), ct == "application/caj", ct == "application/msword", ct == "application/rtf", ct == "application/x-rtf",
		ct == "application/vnd.oasis.opendocument.text", strings.Contains(ct, "wordprocessingml"),
		ct == "application/x-latex", ct == "application/x-tex":
		return "6"
	}
	return ""
}
