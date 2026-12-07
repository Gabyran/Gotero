//go:build mygo_v0_pending

package app

const prefShowAttachmentFilenames = "showAttachmentFilenames"

func (a *App) showAttachmentFilenames() bool {
	return a.st.Pref(prefShowAttachmentFilenames, "false") == "true"
}

func (a *App) attachmentDisplayName(title, file string) string {
	if a.showAttachmentFilenames() {
		if name := attachmentBaseName(file); name != "" {
			return name
		}
	}
	return title
}

func (a *App) setShowAttachmentFilenames(on bool) {
	if err := a.st.SetPref(prefShowAttachmentFilenames, boolPref(on)); err != nil {
		a.setStatus(err.Error())
		return
	}
	a.invalidate()
}
