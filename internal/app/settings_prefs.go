package app

import (
	"context"
	"encoding/json"
	"io/fs"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"gotero/internal/attachname"
	"gotero/internal/cite"
	"gotero/internal/connector"
	"gotero/internal/store"
	"gotero/web"
)

const (
	prefRenameLinked    = "autoRenameFiles.linked"
	prefRenameTemplate  = "attachmentRenameTemplate"
	prefPDFHandler      = "fileHandler.pdf"
	prefEPUBHandler     = "fileHandler.epub"
	prefSnapshotHandler = "fileHandler.snapshot"
	prefColorScheme     = "general.colorScheme"
	prefQuickCopy       = "export.quickCopy.setting"
	prefQuickCopyLang   = "export.quickCopy.locale"
	prefExportLocale    = "export.lastLocale"
	prefReaderScale     = "reader.defaultScale"
	prefDefaultZoom     = "reader.defaultZoom"
	prefOpenInTab       = "reader.openInTab"
	prefReaderSidebar   = "reader.sidebarOpen"
	prefReaderContext   = "reader.contextOpen"
	prefBaseDir         = store.BaseAttachmentPathPref
	prefBundledStyles   = "styles.bundled"
	prefSnapshots       = connector.PrefAutomaticSnapshots
	prefAssociated      = connector.PrefDownloadAssociatedFiles
	defaultQuickStyle   = "http://www.zotero.org/styles/chicago-notes-bibliography"
	defaultQuickLocale  = "zh-CN"
)

const zoom100 = "100"

func (a *App) readerDefaultZoom() string {
	switch v := a.st.Pref(prefDefaultZoom, scalePageFit); v {
	case scalePageWidth, scalePageFit, zoom100:
		return v
	}
	return scalePageFit
}

func (a *App) autoRenameLinked() bool { return a.st.Pref(prefRenameLinked, "false") == "true" }

func (a *App) autoSnapshots() bool { return a.st.PrefBool(prefSnapshots, true) }

func (a *App) downloadAssociatedFiles() bool { return a.st.PrefBool(prefAssociated, true) }

func (a *App) shouldAutoRename(d connector.ItemData) bool {
	if !a.autoRename() {
		return false
	}
	if renamable(d) {
		return true
	}
	return d.LinkMode == "linked_file" && recognizable(d.ContentType) && a.autoRenameLinked()
}

func (a *App) renameTemplate() string {
	t := a.st.Pref(prefRenameTemplate, attachname.DefaultTemplate)
	if _, err := attachname.Parse(t); err != nil || strings.TrimSpace(t) == "" {
		return attachname.DefaultTemplate
	}
	return t
}

func (a *App) fileHandlerIsSystem(pref string) bool { return a.fileHandler(pref) == "system" }

func (a *App) pdfOpensInSystem() bool { return a.fileHandlerIsSystem(prefPDFHandler) }

func (a *App) epubOpensInSystem() bool { return a.fileHandlerIsSystem(prefEPUBHandler) }

func (a *App) snapshotOpensInSystem() bool { return a.fileHandlerIsSystem(prefSnapshotHandler) }

func (a *App) readerSidebarOpen() bool { return a.prefFeatureOn(prefReaderSidebar, true) }

func (a *App) colorScheme() mygo.ThemeSource {
	switch a.st.Pref(prefColorScheme, "auto") {
	case "light":
		return mygo.ThemeLight
	case "dark":
		return mygo.ThemeDark
	}
	return mygo.ThemeSystem
}

func (a *App) applyColorScheme() {
	src := a.colorScheme()
	if a.set.applyTheme != nil {
		a.set.applyTheme(src)
		return
	}
	mygo.Theme.SetSource(src)
}

type quickCopyFormat struct {
	style      string
	translator string
	locale     string
	html       bool
}

func (a *App) quickCopyFormat(ctx context.Context) quickCopyFormat {
	f := quickCopyFormat{locale: a.st.Pref(prefQuickCopyLang, defaultQuickLocale)}
	if raw := a.st.Pref(prefQuickCopy, ""); raw != "" {
		if p, err := cite.ParseQuickCopyFormat(raw); err == nil {
			switch p.Mode {
			case "bibliography":
				f.style, f.html = p.ID, p.ContentType == "html"
			case "export":
				f.translator = p.ID
			}
		}
	}
	if f.translator != "" {
		return f
	}
	if f.style == "" {
		f.style = a.st.Pref("cite.style", "")
	}
	if f.style != "" {
		if _, err := a.st.Get(ctx, f.style); err == nil {
			return f
		}
	}
	f.style = ""
	styles, _ := cite.NewStyleManager(a.st).List(ctx)
	for _, s := range styles {
		if s.ID == defaultQuickStyle {
			f.style = s.ID
		}
	}
	if f.style == "" && len(styles) > 0 {
		f.style = styles[0].ID
	}
	return f
}

func (a *App) setQuickCopyFormat(f quickCopyFormat) error {
	setting := "export=" + f.translator
	if f.translator == "" {
		head := "bibliography"
		if f.html {
			head += "/html"
		}
		setting = head + "=" + f.style
	}
	if err := a.st.SetPref(prefQuickCopy, setting); err != nil {
		return err
	}
	return a.st.SetPref(prefQuickCopyLang, f.locale)
}

var bundled struct {
	once   sync.Once
	styles []*cite.Style
	ids    map[string]bool
	err    error
}

func bundledStyles() ([]*cite.Style, map[string]bool, error) {
	bundled.once.Do(func() {
		bundled.ids = map[string]bool{}
		names, err := fs.Glob(web.CiteStyles, "*.csl")
		if err != nil {
			bundled.err = err
			return
		}
		for _, name := range names {
			raw, err := fs.ReadFile(web.CiteStyles, name)
			if err != nil {
				bundled.err = err
				return
			}
			s, err := cite.ParseStyle(string(raw))
			if err != nil {
				continue
			}
			s.FileName = name
			bundled.styles = append(bundled.styles, s)
			bundled.ids[s.ID] = true
		}
	})
	return bundled.styles, bundled.ids, bundled.err
}

func styleNewer(a, b string) bool {
	ta, ea := time.Parse(time.RFC3339, strings.TrimSpace(a))
	tb, eb := time.Parse(time.RFC3339, strings.TrimSpace(b))
	if ea != nil || eb != nil {
		return a > b
	}
	return ta.After(tb)
}

func (a *App) installBundledStyles() error {
	ctx := context.Background()
	styles, _, err := bundledStyles()
	if err != nil {
		return err
	}
	raw := a.st.Pref(prefBundledStyles, "")
	var seen []string
	if raw == "" {
		_ = a.st.Delete(ctx, "http://example.org/styles/note-no-bib")
	} else {
		_ = json.Unmarshal([]byte(raw), &seen)
	}
	had := map[string]bool{}
	for _, id := range seen {
		had[id] = true
	}
	installed, err := a.st.List(ctx)
	if err != nil {
		return err
	}
	cur := map[string]*cite.Style{}
	for _, s := range installed {
		cur[s.ID] = s
	}
	changed := false
	for _, s := range styles {
		old, ok := cur[s.ID]
		if (!ok && !had[s.ID]) || (ok && styleNewer(s.Updated, old.Updated)) {
			if err := a.st.Put(ctx, s); err != nil {
				return err
			}
			if a.citeSvc != nil {
				a.citeSvc.Invalidate(s.ID)
			}
		}
		if !had[s.ID] {
			had[s.ID] = true
			seen = append(seen, s.ID)
			changed = true
		}
	}
	if changed {
		b, _ := json.Marshal(seen)
		return a.st.SetPref(prefBundledStyles, string(b))
	}
	return nil
}
