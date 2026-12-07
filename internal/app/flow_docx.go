//go:build mygo_v0_pending

package app

import (
	"errors"
	"io"
	"path/filepath"

	"gotero/internal/docx"
	"gotero/internal/flowdoc"
)

func (r *flowReader) loadDocx(rc io.ReadSeekCloser) error {
	name := filepath.Base(r.opts.Path)
	var doc *docx.Document
	var err error
	if ra, ok := rc.(io.ReaderAt); ok {
		size, serr := rc.Seek(0, io.SeekEnd)
		if serr == nil {
			if _, err = rc.Seek(0, io.SeekStart); err == nil {
				doc, err = docx.NewReaderAt(ra, size, name)
			}
		} else {
			err = serr
		}
	}
	if doc == nil && err == nil {
		var data []byte
		data, err = io.ReadAll(rc)
		if err == nil {
			doc, err = docx.Parse(data, name)
		}
	}
	if doc == nil && errors.Is(err, docx.ErrLegacy) {
		if data, cerr := convertLegacyDoc(r.opts.Path); cerr == nil {
			if converted, perr := docx.Parse(data, name+"x"); perr == nil {
				doc, err = converted, nil
			}
		}
	}
	if doc == nil {
		rc.Close()
		r.docxFailure(err)
		return nil
	}
	r.closer = rc
	r.res = doc.ReadFile
	tree := doc.Node()
	parsed, perr := flowdoc.Parse(tree, flowdoc.Options{LoadResource: doc.ReadFile})
	if perr != nil {
		r.setFailure("这个文档读不出来", perr.Error(), false)
		return nil
	}
	ensureImageBlocks(parsed)
	if len(parsed.Blocks) == 0 {
		r.setFailure("没有找到正文", "这个文档里没有可以显示的文字。", false)
		return nil
	}
	if doc.Title == "" {
		parsed.Title = ""
	}
	ch := &flowChapter{index: 0, title: doc.Title, doc: parsed, node: tree, body: flowBody(tree)}
	r.docsMu.Lock()
	r.snap = ch
	r.docs[0] = ch
	r.docsMu.Unlock()
	r.cur = 0
	r.buildSnapshotTOC(parsed)
	r.recordFileInfo()
	return nil
}

func (r *flowReader) docxFailure(err error) {
	switch {
	case errors.Is(err, docx.ErrEncrypted):
		r.setFailure("这个文档加了密码", "先用 Word 去掉密码，再用系统默认应用打开。", false)
	case errors.Is(err, docx.ErrLegacy):
		r.setFailure("老版本的 .doc 格式暂不支持", "请用 Word 把文件另存为 .docx，或者用系统默认应用打开。", false)
	case errors.Is(err, docx.ErrCorrupt):
		r.setFailure("文件打不开或已损坏", "这个 .docx 不是完整的文件，可能下载坏了。", false)
	default:
		r.setFailure("这个文档读不出来", r.failureText(err), false)
	}
}
