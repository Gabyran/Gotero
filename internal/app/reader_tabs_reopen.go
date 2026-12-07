//go:build mygo_v0_pending

package app

func (r *nativeReader) reopenAttachmentTabs() {
	app := r.opts.App
	if app == nil || r.opts.Key == "" {
		return
	}
	path, _ := app.attachmentFilePath(r.opts.Key)
	for _, tab := range app.tabs().list {
		if tab == nil || tab.r == nil || tab.r == r {
			continue
		}
		other := tab.r
		if other.opts.Key != r.opts.Key {
			if path == "" {
				continue
			}
			otherPath, err := app.attachmentFilePath(other.opts.Key)
			if err != nil || otherPath != path {
				continue
			}
		}
		page := other.currentPage()
		if err := other.reopenDocument(); err != nil {
			other.status = "重新打开失败：" + err.Error()
			continue
		}
		other.loadAnnotations()
		other.openPage = clampInt(page, 0, max(0, other.pages-1))
	}
}
