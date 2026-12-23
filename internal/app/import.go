package app

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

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

func (a *App) setAddState(busy bool, msg string) {
	a.addBusy = busy
	a.addMsg = msg
	is := a.imp.sig(a)
	is.addBusy.Set(busy)
	is.addMsg.Set(msg)
}

func (a *App) openAdd() {
	if a.addWin != nil {
		a.addWin.Focus()
		return
	}
	a.addID = ""
	a.addMsg = ""
	a.addBusy = false
	is := a.imp.sig(a)
	is.addID.Set("")
	is.addMsg.Set("")
	is.addBusy.Set(false)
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

func (a *App) addView() {
	a.useTheme()
	a.langScope(func() {
		is := a.imp.sig(a)

		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(spaceInset), s.Gap(spacePair)).Children(func() {
			ui.Text("DOI / ISBN").Style(s.FontSize(12), s.FontWeight(s.Bold))
			ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				ui.TextInput(is.addID).Placeholder("10.1038/… 或 978-…").
					OnChange(func() { a.addID = is.addID.Peek() }).
					OnSubmit(a.lookup).
					Key("add-id").Style(s.Grow(1))
				ui.Button("添加").Key("add-submit").Disabled(is.addBusy).OnClick(a.lookup)
			})
			ui.Text("按识别规则自动查询，并将条目添加到当前文库。").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			ui.Text(func() string {
				msg := is.addMsg.Get()
				if msg == "" {
					return " "
				}
				return msg
			}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		})
	})
}

func (a *App) lookup() {
	if a.addBusy {
		return
	}
	id := strings.TrimSpace(a.addID)
	if id == "" {
		a.setAddState(false, "先填 DOI 或 ISBN")
		return
	}
	a.setAddState(true, "查询中…")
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
			a.setAddState(false, msg)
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
