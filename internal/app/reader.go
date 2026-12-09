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
	switch a.attachmentViewType(attID, content) {
	case "caj":
		if a.openNative != nil {
			a.openNative(attID)
			return
		}
		a.openNativeReaderFind(attID, find)
		return
	case "docx":
		if a.docxOpensInSystem() {
			a.openExternal(attID)
			return
		}
		if a.st == nil {
			a.setStatus("没有文库，打不开这个附件")
			return
		}
		a.openTabFind(attID, find)
		return
	case "markdown":
		if a.markdownOpensInSystem() {
			a.openExternal(attID)
			return
		}
		if a.st == nil {
			a.setStatus("没有文库，打不开这个附件")
			return
		}
		a.openTabFind(attID, find)
		return
	}
	switch content {
	case "application/pdf":
		if a.pdfOpensInSystem() {
			a.openExternal(attID)
			return
		}
		if a.openNative != nil {
			a.openNative(attID)
			return
		}
		a.openNativeReaderFind(attID, find)
		return
	case "application/epub+zip":
		if a.epubOpensInSystem() {
			a.openExternal(attID)
			return
		}
		if a.st == nil {
			a.setStatus("没有文库，打不开这个附件")
			return
		}
		a.openTabFind(attID, find)
		return
	case "text/html", "application/xhtml+xml":
		if a.snapshotOpensInSystem() {
			a.openExternal(attID)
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
