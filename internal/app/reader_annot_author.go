package app

import (
	"slices"
	"sort"
	"strings"

	"gotero/internal/nreader"
)

func (r *nativeReader) filterAuthors() []string {
	var out []string
	for _, a := range r.annots {
		name := strings.TrimSpace(a.AuthorName)
		if name != "" && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	cur := strings.TrimSpace(r.opts.Author)
	if i := slices.Index(out, cur); i > 0 {
		out = append([]string{cur}, append(out[:i:i], out[i+1:]...)...)
	}
	return out
}

func (r *nativeReader) annotByAuthor(a nreader.Annotation) bool {
	if len(r.annotSelAuthors) == 0 {
		return true
	}
	return slices.Contains(r.annotSelAuthors, strings.TrimSpace(a.AuthorName))
}

func (r *nativeReader) toggleAnnotAuthor(author string) {
	if i := slices.Index(r.annotSelAuthors, author); i >= 0 {
		r.annotSelAuthors = slices.Delete(r.annotSelAuthors, i, i+1)
		r.wp3bBump()
		return
	}
	r.annotSelAuthors = append(r.annotSelAuthors, author)
	r.wp3bBump()
}
