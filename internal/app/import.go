package app

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type addLookupState struct {
	mu   sync.Mutex
	busy bool
}

var (
	addLookupsMu sync.Mutex
	addLookups   = map[*App]*addLookupState{}
)

func (a *App) addLookupState() *addLookupState {
	addLookupsMu.Lock()
	defer addLookupsMu.Unlock()
	st := addLookups[a]
	if st == nil {
		st = &addLookupState{}
		addLookups[a] = st
	}
	return st
}

func (a *App) addBusy() bool {
	st := a.addLookupState()
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.busy
}

func (a *App) tryStartAddLookup() bool {
	st := a.addLookupState()
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.busy {
		return false
	}
	st.busy = true
	return true
}

func (a *App) finishAddLookup() {
	st := a.addLookupState()
	st.mu.Lock()
	st.busy = false
	st.mu.Unlock()
}

func (a *App) importFile() {
	paths, err := a.openDialog(mygo.OpenDialogOptions{
		Title:    importFilesTitle,
		Multiple: true,
		Filters: []mygo.FileFilter{
			{Name: "文献数据文件", Extensions: []string{"ris", "bib", "bibtex", "enw", "json", "xml", "txt"}},
		},
	})
	if err != nil || len(paths) == 0 {
		return
	}
	a.openImportOptions(paths)
}

func (a *App) importPath(path string) {
	a.importPaths([]string{path})
}

func (a *App) openAdd() {
	if a.addWin != nil {
		a.addWin.Focus()
		return
	}
	a.addID = ""
	a.addMsg = ""
	a.addWin = mygo.NewWindow(mygo.WindowOptions{
		Title:     tr("通过标识符添加"),
		Width:     460,
		Height:    180,
		MinWidth:  380,
		MinHeight: 150,
		Content:   ui.View(a.addView),
	})
	a.addWin.OnClosed(func() { a.addWin = nil })
	a.addWin.Show()
	a.addWin.Focus()
}

func (a *App) addView(c *ui.Context) {
	t := c.Theme()
	busy := a.addBusy()
	ui.Column(c).Fill().Padding(18).Gap(10).Children(func() {
		ui.Text(c, "DOI / ISBN").FontSize(12).Bold()
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.TextInput(c.Key("add-id"), &a.addID).Grow(1).Placeholder("10.1038/… 或 978-…")
			if ui.Button(c.Key("add-submit"), "添加").Disabled(busy).Clicked() {
				a.lookup()
			}
		})
		ui.Text(c, "按识别规则自动查询，并将条目添加到当前文库。").FontSize(11).TextColor(t.TextMuted)
		msg := a.addMsg
		if msg == "" {
			msg = " "
		}
		ui.Text(c, msg).FontSize(11).TextColor(t.TextMuted)
	})
}

func (a *App) lookup() {
	if a.addBusy() {
		return
	}
	id := strings.TrimSpace(a.addID)
	if id == "" {
		a.addMsg = "先填 DOI 或 ISBN"
		if a.addWin != nil {
			a.addWin.Invalidate()
		}
		return
	}
	if !a.tryStartAddLookup() {
		return
	}
	a.addMsg = "查询中…"
	if a.addWin != nil {
		a.addWin.Invalidate()
	}
	a.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		var msg string
		tr, release, err := a.translator(ctx)
		if err != nil {
			msg = "识别出错：" + err.Error()
		} else {
			defer release()
			res, err := tr.Lookup(ctx, id)
			if err != nil {
				msg = "查询出错：" + err.Error()
			} else {
				n, err := a.saveTranslated(ctx, res.Items)
				if err != nil {
					msg = err.Error()
				} else {
					msg = "添加了 " + itoa(n) + " 条"
				}
			}
		}
		a.onUI(func() {
			a.finishAddLookup()
			a.addMsg = msg
			if a.addWin != nil {
				a.addWin.Invalidate()
			}
		})
	})
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits []byte
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}
