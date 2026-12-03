package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/cite"
)

type createBibState struct {
	open     bool
	ids      []int64
	names    []string
	styleIDs map[string]string
	style    string
	mode     string
	method   string
	locale   string
	shown    string
	locks    map[string]string
}

const defaultBibLocale = "zh-CN"

func bibLocaleLabel(id string) string {
	for _, l := range createBibLocales {
		if l.id == id {
			return l.label
		}
	}
	return id
}

func bibLocaleID(label string) string {
	for _, l := range createBibLocales {
		if l.label == label {
			return l.id
		}
	}
	return ""
}

func (a *App) styleDefaultLocales(ctx context.Context) map[string]string {
	out := map[string]string{}
	list, err := a.st.List(ctx)
	if err != nil {
		return out
	}
	byID := make(map[string]*cite.Style, len(list))
	for _, s := range list {
		byID[s.ID] = s
	}
	for _, s := range list {
		loc := s.DefaultLocale
		if s.IsDependent() && loc == "" {
			if parent := byID[s.Parent]; parent != nil {
				loc = parent.DefaultLocale
			}
		}
		if loc != "" {
			out[s.ID] = loc
		}
	}
	return out
}

func createBibLocaleDefault(fallback string) string {
	for _, l := range createBibLocales {
		if l.id == fallback {
			return fallback
		}
	}
	return defaultBibLocale
}

func (a *App) regularIDs(ids []int64) []int64 {
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if a.isRegular(id) {
			out = append(out, id)
		}
	}
	return out
}

func (a *App) openCreateBib(ids []int64) {
	ids = a.regularIDs(ids)
	if len(ids) == 0 {
		a.setStatus("先选一条条目")
		return
	}
	if err := a.seedStyles(); err != nil {
		a.logf("bib: %v", err)
	}
	list, err := a.st.List(context.Background())
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	d := &a.bib
	*d = createBibState{ids: ids, styleIDs: map[string]string{}, mode: "cite", method: "clip"}
	for _, s := range list {
		if s.Hidden {
			continue
		}
		d.names = append(d.names, s.Title)
		d.styleIDs[s.Title] = s.ID
	}
	if len(d.names) == 0 {
		a.setStatus("没有装样式")
		return
	}
	f := a.quickCopyFormat(context.Background())
	for _, name := range d.names {
		if d.styleIDs[name] == f.style {
			d.style = name
		}
	}
	if d.style == "" {
		d.style = d.names[0]
	}
	d.locks = a.styleDefaultLocales(context.Background())
	loc := a.st.Pref(prefExportLocale, "")
	if loc == "" {
		loc = f.locale
	}
	d.locale = createBibLocaleDefault(loc)
	d.open = true
}

func (a *App) createBibDialog(c *ui.Context) {
	d := &a.bib
	ui.Modal(c, &d.open, func() {
		ui.Column(c).Width(380).Gap(10).Children(func() {
			ui.Text(c, "创建引注/参考文献表").Bold()
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "参考文献样式:")
				ui.Select(c, &d.style, d.names).Grow(1).Label("参考文献样式")
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "语言：")
				lock := d.locks[d.styleIDs[d.style]]
				if lock != "" {
					d.shown = bibLocaleLabel(lock)
				} else {
					d.shown = bibLocaleLabel(d.locale)
				}
				labels := make([]string, 0, len(createBibLocales))
				for _, l := range createBibLocales {
					labels = append(labels, l.label)
				}
				sel := ui.Select(c, &d.shown, labels).Grow(1).Label("语言")
				sel.Disabled(lock != "")
				if lock == "" && sel.Changed() {
					if id := bibLocaleID(d.shown); id != "" {
						d.locale = id
					}
				}
			})
			ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "输出模式:")
				ui.Radio(c, &d.mode, "cite", "引注")
				ui.Radio(c, &d.mode, "bib", "参考文献表")
			})
			ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "输出方法:")
				ui.Radio(c, &d.method, "clip", "复制到剪贴板")
				ui.Radio(c, &d.method, "html", "另存为 HTML")
			})
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, "取消").Clicked() {
					d.open = false
				}
				if ui.PrimaryButton(c, "确定").Clicked() {
					a.confirmCreateBib()
				}
			})
		})
	})
}

func (a *App) confirmCreateBib() {
	d := &a.bib
	if !d.open || len(d.ids) == 0 {
		return
	}
	ids := d.ids
	styleID := d.styleIDs[d.style]
	mode := d.mode
	locale := d.locale
	if d.locks[styleID] != "" {
		locale = ""
	}
	save := d.method == "html"
	d.open = false
	if styleID == "" {
		a.setStatus("先选一个样式")
		return
	}
	if err := a.st.SetPref(prefExportLocale, d.locale); err != nil {
		a.logf("bib: %v", err)
	}
	a.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		var path string
		if save {
			p, err := a.saveDialog(mygo.SaveDialogOptions{
				Title:       "另存为 HTML",
				DefaultPath: createBibName(mode),
				Filters:     []mygo.FileFilter{{Name: "HTML", Extensions: []string{"html"}}},
			})
			if err != nil {
				a.setStatus(err.Error())
				return
			}
			if p == "" {
				return
			}
			path = p
		}
		a.setStatus("正在生成…")
		content, err := a.createBibContent(ctx, ids, styleID, locale, mode == "cite")
		if err != nil {
			a.logf("bib: %v", err)
			a.setStatus("引文出错：" + err.Error())
			return
		}
		label := "参考文献表"
		if mode == "cite" {
			label = "引注"
		}
		if save {
			if err := os.WriteFile(path, []byte(createBibHTML(content.HTML)), 0o644); err != nil {
				a.setStatus("保存出错：" + err.Error())
				return
			}
			a.setStatus("已保存" + label + "到 " + filepath.Base(path))
			return
		}
		if err := a.writeClipboard(*content); err != nil {
			a.setStatus("剪贴板出错：" + err.Error())
			return
		}
		a.setStatus("已复制" + label + "：" + truncate(content.Text, 80))
	})
}

func (a *App) createBibContent(ctx context.Context, ids []int64, styleID, locale string, citation bool) (*cite.Content, error) {
	items, err := a.copyItems(ctx, ids)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, errors.New("没有可复制的文献")
	}
	if a.imp.bibQuote != nil {
		return a.imp.bibQuote(ctx, items, styleID, citation)
	}
	svc, err := a.citeRuntime()
	if err != nil {
		return nil, err
	}
	return a.createBibWith(ctx, svc, items, styleID, locale, citation)
}

func (a *App) createBibWith(ctx context.Context, svc *cite.Service, items []map[string]any, styleID, locale string, citation bool) (*cite.Content, error) {
	if a.styleDefaultLocales(ctx)[styleID] != "" {
		locale = ""
	}
	conv, err := cite.NewConverter(locale)
	if err != nil {
		return nil, err
	}
	qc := cite.NewQuickCopy(svc, conv)
	qc.DefaultLocale = locale
	content, err := qc.Content(ctx, "bibliography="+styleID, items, citation)
	if err != nil {
		return nil, err
	}
	if content.Text == "" && content.HTML == "" {
		return nil, errors.New("样式没有输出")
	}
	return content, nil
}

func createBibName(mode string) string {
	if mode == "cite" {
		return "引注.html"
	}
	return "参考文献表.html"
}

func createBibHTML(body string) string {
	if !strings.Contains(body, "csl-bib-body") {
		body = `<div class="csl-bib-body">` + body + `</div>`
	}
	return "<!DOCTYPE html>\n<html>\n<head>\n<meta charset=\"utf-8\">\n</head>\n<body>\n" + body + "\n</body>\n</html>\n"
}
