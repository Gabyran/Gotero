package web

import (
	"embed"
	"io/fs"
)

//go:embed all:translate
var translateFS embed.FS

//go:embed all:cite/styles
var citeFS embed.FS

const TranslatorsCommit = "9d04f4b8b4e44b46782c8572fdb834147df18979"

var (
	Translate  = sub(translateFS, "translate")
	CiteStyles = sub(citeFS, "cite/styles")
)

func TranslatorBundle() ([]byte, error) {
	return fs.ReadFile(Translate, "translators.zip")
}

func sub(fsys fs.FS, name string) fs.FS {
	dir, err := fs.Sub(fsys, name)
	if err != nil {
		panic(err)
	}
	return dir
}