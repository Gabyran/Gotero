//go:build mygo_v0_pending

package app

import (
	"path"
	"path/filepath"
	"strings"

	"gotero/internal/reader"
)

const (
	prefDocxHandler     = "fileHandler.docx"
	prefMarkdownHandler = "fileHandler.markdown"
)

func (a *App) docxOpensInSystem() bool { return a.fileHandlerIsSystem(prefDocxHandler) }

func (a *App) markdownOpensInSystem() bool { return a.fileHandlerIsSystem(prefMarkdownHandler) }

func (a *App) attachmentViewType(attID int64, content string) string {
	att := reader.Attachment{ContentType: content}
	if a.st != nil {
		if p, ct, err := a.st.AttachmentPath(attID); err == nil {
			if att.ContentType == "" {
				att.ContentType = ct
			}
			name := p
			if strings.HasPrefix(name, "storage:") {
				name = strings.TrimPrefix(name, "storage:")
			} else if name != "" {
				name = filepath.Base(name)
			}
			att.Filename = name
			if att.Filename == "" {
				att.Filename = path.Base(att.Key)
			}
		}
	}
	return att.ViewType()
}
