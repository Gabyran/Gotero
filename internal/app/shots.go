//go:build mygo_v0_pending

package app

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"gotero/internal/sync"
)

func (a *App) partsShots(dir string) {
	os.MkdirAll(dir, 0o755)
	log := func(format string, args ...any) {
		line := fmt.Sprintf(format, args...)
		f, err := os.OpenFile(filepath.Join(dir, "shots.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err == nil {
			fmt.Fprintln(f, line)
			f.Close()
		}
	}
	a.createShotReaderItem()
	time.Sleep(2500 * time.Millisecond)
	a.paintShot(filepath.Join(dir, "main.png"))

	a.openSettings()
	time.Sleep(1500 * time.Millisecond)
	if png, err := a.settingsWin.CapturePage(); err == nil {
		os.WriteFile(filepath.Join(dir, "settings.png"), png, 0o644)
	}
	if a.settingsWin != nil {
		a.settingsWin.Close()
		a.settingsWin = nil
	}

	a.openAdd()
	time.Sleep(1200 * time.Millisecond)
	if a.addWin != nil {
		if png, err := a.addWin.CapturePage(); err == nil {
			os.WriteFile(filepath.Join(dir, "add.png"), png, 0o644)
		}
		a.addWin.Close()
		a.addWin = nil
	}

	ris := filepath.Join(dir, "sample.ris")
	os.WriteFile(ris, []byte("TY  - JOUR\nTI  - The physical volcanology of the 1600 eruption of Huaynaputina\nAU  - Adams, Nancy K\nAU  - DeSilva, Shanaka L\nPY  - 2001\nJO  - Bulletin of Volcanology\nER  - \n"), 0o644)
	before, _ := a.countItems()
	a.importPath(ris)
	time.Sleep(9000 * time.Millisecond)
	after, _ := a.countItems()
	log("import ris: items %d -> %d", before, after)
	a.paintShot(filepath.Join(dir, "import.png"))

	a.win.Update(func() {
		if len(a.items) > 0 {
			a.selectItem(0)
		}
	})
	time.Sleep(800 * time.Millisecond)
	mygo.Clipboard.Clear()
	a.copyCitation(true)
	time.Sleep(8000 * time.Millisecond)
	clip := mygo.Clipboard.ReadText()
	log("bibliography clipboard: %q", clip)
	if len(clip) > 0 {
		os.WriteFile(filepath.Join(dir, "bibliography.txt"), []byte(clip), 0o644)
	}
	a.copyCitation(false)
	time.Sleep(6000 * time.Millisecond)
	log("citation clipboard: %q", mygo.Clipboard.ReadText())
	a.paintShot(filepath.Join(dir, "cite.png"))

	if a.shotAttach != 0 {
		time.Sleep(1500 * time.Millisecond)
		a.openAttachment(a.shotAttach, "application/pdf")
		time.Sleep(12000 * time.Millisecond)
		a.paintShot(filepath.Join(dir, "reader.png"))
		anns, _ := a.st.Annotations(a.ctx(), a.shotKey)
		log("annotations stored: %d", len(anns))
		a.closeAllTabs()
		time.Sleep(4000 * time.Millisecond)
		a.openAttachment(a.shotAttach, "application/pdf")
		time.Sleep(10000 * time.Millisecond)
		a.paintShot(filepath.Join(dir, "reader-reopened.png"))
		anns, _ = a.st.Annotations(a.ctx(), a.shotKey)
		log("annotations after reopen: %d", len(anns))
		a.closeAllTabs()
	}
	if os.Getenv("GOTERO_SHOT_STAY") == "" {
		mygo.App.Quit()
	}
}

func (a *App) clearShotAnnotations(attID int64) {
	r, err := a.st.Query(`SELECT item FROM annotations WHERE parent=?`, attID)
	if err != nil {
		return
	}
	var ids []int64
	for r.Next() {
		ids = append(ids, r.Int("item"))
	}
	for _, id := range ids {
		for _, q := range []string{
			`DELETE FROM annotations WHERE item=?`,
			`DELETE FROM annotation_image WHERE item=?`,
			`DELETE FROM tags WHERE item=?`,
			`DELETE FROM search WHERE rowid=?`,
			`DELETE FROM bodies WHERE item=?`,
			`DELETE FROM items WHERE id=?`,
		} {
			a.st.Exec(q, id)
		}
	}
}

func (a *App) countItems() (int, error) {
	r, err := a.st.Query(`SELECT count(*) AS n FROM items WHERE listable=1 AND deleted=0`)
	if err != nil {
		return 0, err
	}
	if r.Next() {
		return int(r.Int("n")), nil
	}
	return 0, nil
}

func (a *App) createShotReaderItem() {
	path := os.Getenv("GOTERO_SHOT_PDF")
	if path == "" {
		return
	}
	key := "SHOTPDF1"
	if err := os.MkdirAll(filepath.Join(a.dir, "storage", key), 0o755); err != nil {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	name := filepath.Base(path)
	if err := os.WriteFile(filepath.Join(a.dir, "storage", key, name), data, 0o644); err != nil {
		return
	}
	lib := sync.Library{Type: sync.UserLibrary, ID: 1}
	parent := map[string]any{"itemType": "book", "title": "Shot reader fixture", "date": "2001"}
	a.st.PutObject(a.ctx(), lib, sync.TypeItem, &sync.Object{Key: "SHOTBOOK", Version: 1, Data: parent})
	att := map[string]any{"itemType": "attachment", "parentItem": "SHOTBOOK", "linkMode": "imported_file", "contentType": "application/pdf", "filename": name, "title": name}
	a.st.PutObject(a.ctx(), lib, sync.TypeItem, &sync.Object{Key: key, Version: 1, Data: att})
	r, err := a.st.Query(`SELECT id FROM items WHERE key=?`, key)
	if err == nil && r.Next() {
		a.shotAttach = r.Int("id")
		a.shotKey = key
		a.clearShotAnnotations(a.shotAttach)
	}
}
