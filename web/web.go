package web

import (
	"embed"
	"io/fs"
)

//go:embed all:translate
var translateFS embed.FS

//go:embed all:cite/styles
var citeFS embed.FS

const (
	TranslatorsCommit = "7c0e26330ccc7cbdbc26df09f66a3067a0b17f84"
	TranslatorsCNCommit = "874a2bf69b91a50bf412e7ac6b2087680c16893d"
)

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