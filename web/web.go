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
	TranslatorsCommit = "b8ffbf0fae5f4017ecf6250b95072e25ca7f6d5d"
	TranslatorsCNCommit = "527c5fc1865ac86398c31d3fbd7e43a03116d8ef"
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