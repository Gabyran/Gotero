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
	"gotero/internal/icons"
)

type createBibState struct {
	open        bool
	ids         []int64
	names       []string
	styleIDs    map[string]string
	style       string
	recent      []string
	mode        string
	method      string
	locale      string
	shown       string
	locks       map[string]string
	previewKey  string
	previewText string
	previewErr  string
	loading     bool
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

func mergeBibRecentStyles(prev []string, names []string, current string) []string {
	valid := make(map[string]bool, len(names))
	for _, n := range names {
		valid[n] = true
	}
	var out []string
	seen := map[string]bool{current: true}
	for _, n := range prev {
		if valid[n] && !seen[n] {
			seen[n] = true
			out = append(out, n)
			if len(out) >= 2 {
				return out
			}
		}
	}
	for _, pref := range []string{"APA", "Chicago", "GB/T 7714", "MLA"} {
		for _, n := range names {
			if !seen[n] && strings.Contains(n, pref) {
				seen[n] = true
				out = append(out, n)
				if len(out) >= 2 {
					return out
				}
				break
			}
		}
	}
	for _, n := range names {
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
			if len(out) >= 2 {
				return out
			}
		}
	}
	return out
}

func (a *App) openCreateBib(ids []int64) {
	ids = a.regularIDs(ids)
	if len(ids) == 0 {
		a.setStatus(tr("先选一条条目"))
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
	prevRecent := append([]string(nil), a.bib.recent...)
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
		a.setStatus(tr("没有装样式"))
		d.open = true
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
	d.recent = mergeBibRecentStyles(prevRecent, d.names, d.style)
	d.locks = a.styleDefaultLocales(context.Background())
	loc := a.st.Pref(prefExportLocale, "")
	if loc == "" {
		loc = f.locale
	}
	d.locale = createBibLocaleDefault(loc)
	d.open = true
	a.refreshCreateBibPreview()
}

func (a *App) refreshCreateBibPreview() {
	d := &a.bib
	if len(d.names) == 0 || len(d.ids) == 0 {
		return
	}
	styleID := d.styleIDs[d.style]
	if styleID == "" {
		return
	}
	locale := d.locale
	if d.locks[styleID] != "" {
		locale = ""
	}
	citation := d.mode == "cite"
	key := styleID + "|" + d.mode + "|" + locale + "|" + itoa(len(d.ids))
	if d.previewKey == key {
		return
	}
	d.previewKey = key
	d.loading = true
	d.previewErr = ""
	ids := append([]int64(nil), d.ids...)
	a.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		content, err := a.createBibContent(ctx, ids, styleID, locale, citation)
		a.onUI(func() {
			if a.bib.previewKey != key {
				return
			}
			a.bib.loading = false
			if err != nil {
				a.bib.previewErr = err.Error()
				a.bib.previewText = ""
			} else {
				a.bib.previewErr = ""
				a.bib.previewText = strings.TrimSpace(content.Text)
			}
			a.invalidate()
		})
	})
}

func (a *App) createBibDialog(c *ui.Context) {
	d := &a.bib
	if !d.open {
		return
	}
	th := a.styledTheme(c.Theme())
	w, h := c.Size()
	cardW := float32(500)
	if w > 0 && w-40 < cardW {
		cardW = max(320, w-40)
	}
	maxH := float32(620)
	if h > 0 && h-40 < maxH {
		maxH = max(280, h-40)
	}
	ui.DialogBase(c, &d.open, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.36))
		panel.Width(cardW).MaxHeight(maxH).Padding(0).Gap(0).Radius(12).
			Background(th.Background).Border(1, th.Border).
			Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, 0.28)).Clip()
		ui.Themed(c, th).FillWidth().Children(func() {
			a.createBibContentView(c)
		})
	})
}

func (a *App) createBibView(c *ui.Context) {
	th := a.styledTheme(c.Theme())
	c.SetTheme(th)
	ui.Column(c).Fill().Center().Background(ui.RGBA(0, 0, 0, 0.28)).Children(func() {
		ui.Column(c).Width(500).Radius(12).Background(th.Background).Border(1, th.Border).
			Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, 0.28)).Clip().Children(func() {
			a.createBibContentView(c)
		})
	})
}

func (a *App) createBibContentView(c *ui.Context) {
	d := &a.bib
	th := c.Theme()
	m := margin(th)

	// Header
	ui.Column(c).FillWidth().Padding(18, 22, 14, 22).Gap(4).
		BorderWidth(0, 0, 1, 0).BorderColor(m.Separator).Children(func() {
		ui.Text(c, tr("生成参考文献")).Font(settingsTitleFont).FontSize(19).FontWeight(600).LineHeight(1.3).TextColor(th.Text)
		ui.Text(c, trf("用选中的 %d 个条目。", len(d.ids))).FontSize(12).LineHeight(1.4).TextColor(th.TextMuted)
	})

	if len(d.names) == 0 {
		a.createBibEmptyBody(c, th, m)
	} else {
		a.createBibFormBody(c, th, m)
	}

	a.createBibFooter(c, th, m)
}

func (a *App) createBibEmptyBody(c *ui.Context, th *ui.Theme, m *marginTokens) {
	d := &a.bib
	ui.Column(c).FillWidth().Padding(18, 22).Children(func() {
		ui.Column(c).FillWidth().Background(th.Surface).Border(1, th.Border).Radius(10).
			Padding(28, 24).Gap(8).Center().Children(func() {
			ui.Icon(c, icons.Get("square-dashed")).FontSize(28).TextColor(m.InkQuaternary)
			ui.Text(c, tr("还没装引用样式")).FontSize(14).FontWeight(600).TextColor(th.Text).Margin(4, 0, 0, 0)
			ui.Text(c, tr("到「设置 › 引用」里装一个，\n常用的 GB/T 7714、APA、Chicago 都能一键装。")).
				FontSize(12).LineHeight(1.5).TextColor(th.TextMuted).TextAlign(ui.Center)
			if ui.Button(c.Key("bib-open-settings"), tr("打开设置")).Margin(6, 0, 0, 0).Clicked() {
				d.open = false
				a.set.pane = paneCite
				a.openSettingsFn()
				a.invalidate()
			}
		})
	})
}

func (a *App) createBibFormBody(c *ui.Context, th *ui.Theme, m *marginTokens) {
	d := &a.bib
	const labelW = 54
	ui.Column(c).FillWidth().Padding(16, 22, 18, 22).Gap(12).Children(func() {
		// Style row
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Start).Children(func() {
			ui.Box(c).Width(labelW).Padding(6, 0, 0, 0).Shrink(0).Children(func() {
				ui.Text(c, tr("样式")).FontSize(12.5).TextColor(th.TextMuted).SingleLine()
			})
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(6).Children(func() {
				if ui.Select(c.Key("bib-style"), &d.style, d.names).FillWidth().Label(tr("参考文献样式")).Changed() {
					a.refreshCreateBibPreview()
				}
				var links []string
				for _, rname := range d.recent {
					if rname != "" && rname != d.style && d.styleIDs[rname] != "" {
						links = append(links, rname)
					}
				}
				if len(links) > 0 {
					ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, tr("最近用过：")).FontSize(11.5).TextColor(th.TextMuted).SingleLine().Shrink(0)
						for i, rname := range links {
							if i > 0 {
								ui.Text(c, "·").FontSize(11.5).TextColor(th.TextMuted).SingleLine().Shrink(0)
							}
							btn := ui.ButtonBase(c.Key("bib-recent-" + itoa(i))).Cursor(ui.CursorPointer).MaxWidth(155).Shrink(1).MinWidth(0)
							btn.Children(func() {
								ui.Text(c, rname).FontSize(11.5).TextColor(th.Accent).SingleLine().Shrink(1).MinWidth(0)
							})
							if btn.Clicked() {
								d.style = rname
								a.refreshCreateBibPreview()
							}
						}
					})
				}
			})
		})

		// Mode segmented control row
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Width(labelW).Shrink(0).Children(func() {
				ui.Text(c, tr("生成")).FontSize(12.5).TextColor(th.TextMuted).SingleLine()
			})
			modeIdx := 0
			if d.mode == "bib" {
				modeIdx = 1
			}
			parts := ui.SegmentedBase(c.Key("bib-mode"), &modeIdx, 2)
			track := parts.Track.AlignItems(ui.Stretch).Padding(2).Gap(2).Radius(7).Background(m.Fill).Label(tr("生成")).Shrink(0)
			shadowCol := ui.RGBA(17, 19, 24, 0.08)
			if th.Dark {
				shadowCol = ui.RGBA(0, 0, 0, 0.25)
			}
			segLabels := []string{tr("正文引注"), tr("参考文献表")}
			track.Children(func() {
				for i, label := range segLabels {
					s := parts.Segment(i).Padding(4, 12).Radius(5)
					on := i == modeIdx
					if on {
						s.Background(th.Surface).Border(0.5, m.Separator).Shadow(0, 1, 2, 0, shadowCol)
					} else if s.Hovered() {
						s.Background(m.Fill)
					}
					s.Children(func() {
						if on {
							ui.Text(c, label).FontSize(12.5).FontWeight(500).TextColor(th.Text).SingleLine()
						} else {
							ui.Text(c, label).FontSize(12.5).TextColor(m.InkSecondary).SingleLine()
						}
					})
				}
			})
			if track.Changed() {
				if modeIdx == 1 {
					d.mode = "bib"
				} else {
					d.mode = "cite"
				}
				a.refreshCreateBibPreview()
			}
		})

		// Locale row
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Width(labelW).Shrink(0).Children(func() {
				ui.Text(c, tr("语言")).FontSize(12.5).TextColor(th.TextMuted).SingleLine()
			})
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
			sel := ui.Select(c.Key("bib-locale"), &d.shown, labels).MinWidth(185).Label(tr("语言")).Disabled(lock != "")
			if lock == "" && sel.Changed() {
				if id := bibLocaleID(d.shown); id != "" {
					d.locale = id
					a.refreshCreateBibPreview()
				}
			}
			if lock != "" {
				hint := trf("这个样式固定用 %s", bibLocaleLabel(lock))
				if strings.HasPrefix(lock, "zh") {
					hint = tr("这个样式固定用中文")
				}
				ui.Text(c, hint).FontSize(12).TextColor(th.TextMuted).SingleLine().Shrink(1).MinWidth(0)
			}
		})

		// Preview section
		ui.Column(c).FillWidth().Gap(6).Margin(2, 0, 0, 0).Children(func() {
			ui.Text(c, tr("预览")).FontSize(12.5).TextColor(th.TextMuted)
			box := ui.Column(c).FillWidth().Background(th.Surface).Border(1, th.Border).Radius(10).Padding(12, 16)
			if d.mode == "bib" {
				box.MinHeight(110).MaxHeight(168)
			} else {
				box.MinHeight(46).MaxHeight(120)
			}
			box.Children(func() {
				ui.Scroll(c).FillWidth().Grow(1).Shrink(1).MinHeight(0).Children(func() {
					switch {
					case d.loading && d.previewText == "":
						ui.Text(c, tr("正在生成预览…")).FontSize(12.5).TextColor(th.TextMuted)
					case d.previewErr != "":
						ui.Text(c, d.previewErr).FontSize(12.5).TextColor(m.Mark)
					case d.previewText != "":
						ui.Text(c, d.previewText).Font(settingsTitleFont).FontSize(13).LineHeight(1.6).TextColor(th.Text).Selectable()
					default:
						ui.Text(c, tr("暂无预览")).FontSize(12.5).TextColor(th.TextMuted)
					}
				})
			})
		})
	})
}

func (a *App) createBibFooter(c *ui.Context, th *ui.Theme, m *marginTokens) {
	d := &a.bib
	hint := ""
	if len(d.names) > 0 {
		if d.mode == "bib" {
			hint = tr("复制后可以直接粘贴进 Word")
		} else {
			hint = tr("引注粘贴到正文，参考文献表放文末")
		}
	}
	ui.Row(c).FillWidth().Padding(12, 22).Gap(8).AlignItems(ui.Center).
		Background(th.Background).BorderWidth(1, 0, 0, 0).BorderColor(m.Separator).Children(func() {
		ui.Text(c, hint).FontSize(12).TextColor(th.TextMuted).Grow(1).Shrink(1).MinWidth(0).SingleLine()
		if ui.Button(c.Key("bib-cancel"), tr("取消")).Clicked() {
			d.open = false
		}
		if len(d.names) == 0 {
			ui.PrimaryButton(c.Key("bib-copy"), tr("复制")).Disabled(true)
			return
		}
		if ui.Button(c.Key("bib-save-html"), tr("存成 HTML...")).Clicked() {
			d.method = "html"
			a.confirmCreateBib()
		}
		if ui.PrimaryButton(c.Key("bib-copy"), tr("复制")).Clicked() {
			d.method = "clip"
			a.confirmCreateBib()
		}
	})
}

func (a *App) confirmCreateBib() {
	d := &a.bib
	if !d.open || len(d.ids) == 0 {
		return
	}
	ids := d.ids
	styleID := d.styleIDs[d.style]
	if d.style != "" {
		d.recent = mergeBibRecentStyles(append([]string{d.style}, d.recent...), d.names, "")
	}
	mode := d.mode
	locale := d.locale
	if d.locks[styleID] != "" {
		locale = ""
	}
	save := d.method == "html"
	d.open = false
	if styleID == "" {
		a.setStatus(tr("先选一个样式"))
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
				Title:       tr("另存为 HTML"),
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
		a.setStatus(tr("正在生成…"))
		content, err := a.createBibContent(ctx, ids, styleID, locale, mode == "cite")
		if err != nil {
			a.logf("bib: %v", err)
			a.setStatus(tr("引文出错：") + err.Error())
			return
		}
		label := tr("参考文献表")
		if mode == "cite" {
			label = tr("引注")
		}
		if save {
			if err := os.WriteFile(path, []byte(createBibHTML(content.HTML)), 0o644); err != nil {
				a.setStatus(tr("保存出错：") + err.Error())
				return
			}
			a.setStatus(trf("已保存%s到 %s", label, filepath.Base(path)))
			return
		}
		if err := a.writeClipboard(*content); err != nil {
			a.setStatus(tr("剪贴板出错：") + err.Error())
			return
		}
		a.setStatus(trf("已复制%s：%s", label, truncate(content.Text, 80)))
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
