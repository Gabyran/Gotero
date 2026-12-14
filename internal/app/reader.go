package app

func (a *App) openAttachment(attID int64, content string) {
	a.openAttachmentFind(attID, content, "")
}

func (a *App) openAttachmentFind(attID int64, content, find string) {
	if a.maybeFetchAttachmentOnDemand(attID, content, find) {
		return
	}
	a.openAttachmentDirect(attID, content, find)
}

func (a *App) openAttachmentDirect(attID int64, content, find string) {
	viewType := a.attachmentViewType(attID, content)
	switch viewType {
	case "caj":
		if a.openNative != nil {
			a.openNative(attID)
			return
		}
		a.openNativeReaderFind(attID, find)
		return
	case "docx":
		if h := a.fileHandler(prefDocxHandler); h != "" {
			a.openAttachmentWithHandler(attID, h)
			return
		}
		if a.st == nil {
			a.setStatus("没有文库，打不开这个附件")
			return
		}
		a.openTabFind(attID, find)
		return
	case "markdown":
		if h := a.fileHandler(prefMarkdownHandler); h != "" {
			a.openAttachmentWithHandler(attID, h)
			return
		}
		if a.st == nil {
			a.setStatus("没有文库，打不开这个附件")
			return
		}
		a.openTabFind(attID, find)
		return
	}
	if content == "" && viewType == "pdf" {
		content = "application/pdf"
	}
	switch content {
	case "application/pdf":
		if h := a.fileHandler(prefPDFHandler); h != "" {
			a.openAttachmentWithHandler(attID, h)
			return
		}
		if a.openNative != nil {
			a.openNative(attID)
			return
		}
		a.openNativeReaderFind(attID, find)
		return
	case "application/epub+zip":
		if h := a.fileHandler(prefEPUBHandler); h != "" {
			a.openAttachmentWithHandler(attID, h)
			return
		}
		if a.st == nil {
			a.setStatus("没有文库，打不开这个附件")
			return
		}
		a.openTabFind(attID, find)
		return
	case "text/html", "application/xhtml+xml":
		if h := a.fileHandler(prefSnapshotHandler); h != "" {
			a.openAttachmentWithHandler(attID, h)
			return
		}
		if a.st == nil {
			a.setStatus("没有文库，打不开这个附件")
			return
		}
		a.openTabFind(attID, find)
		return
	}
	a.openExternal(attID)
}
