//go:build mygo_v0_pending

package app

func (a *App) standaloneRecognizable(id int64) bool {
	_, ct, err := a.st.AttachmentPath(id)
	return err == nil && recognizable(ct)
}

func (a *App) importCommands() []command {
	return []command{
		{ID: "add-file", Title: tr("添加文件…"), Run: func() { a.addFiles(0, false) }},
		{ID: "add-file-link", Title: tr("添加文件链接…"), Run: func() { a.addFiles(0, true) }},
		{ID: "attach-file", Title: tr("附加文件…"), Run: func() { a.withItem(func(id int64) { a.addFiles(id, false) }) }},
		{ID: "attach-link", Title: tr("添加网页链接…"), Run: func() { a.withItem(a.openLinkURI) }},
		{ID: "recognize", Title: tr("检索元数据"), Run: func() { a.withItem(a.recognizeID) }},
		{ID: "rename-file", Title: tr("按上级元数据重命名文件"), Run: func() { a.withItem(a.renameID) }},
		{ID: "show-file", Title: revealLabel(), Run: func() { a.withItem(a.revealFile) }},
		{ID: "export-items", Title: tr("导出条目…"), Run: func() { a.withItem(a.exportItem) }},
		{ID: "export-library", Title: tr("导出文库…"), Run: a.exportLibrary},
		{ID: "cancel-import-attachments", Title: tr("取消导入附件"), Run: a.cancelImportAttachments},
	}
}

func (a *App) withItem(f func(int64)) {
	id := a.selectedID()
	if id == 0 {
		a.setStatus(tr("先选一条条目"))
		return
	}
	f(id)
}
