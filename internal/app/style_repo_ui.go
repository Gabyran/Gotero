package app

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/cite"
	"gotero/internal/i18n"
	"gotero/internal/icons"
)

const styleRepoResultLimit = 120

type styleRepoRow struct {
	slug      string
	title     string
	installed bool
}

type styleRepoState struct {
	mu           sync.Mutex
	client       *cite.RepoClient
	win          *mygo.Window
	uiCtx        *ui.Context
	loaded       bool
	previewSeq   atomic.Int64
	previewSlug  string
	previewStyle *cite.Style

	query        *ui.Signal[string]
	entries      *ui.Signal[[]cite.RepoEntry]
	loading      *ui.Signal[bool]
	loadErr      *ui.Signal[string]
	selSlug      *ui.Signal[string]
	previewBusy  *ui.Signal[bool]
	previewErr   *ui.Signal[string]
	previewTitle *ui.Signal[string]
	previewCit   *ui.Signal[string]
	previewBib   *ui.Signal[string]
	statusMsg    *ui.Signal[string]
	installedRev *ui.Signal[int]
}

var styleRepoStates sync.Map

func styleRepoText(zh, en string) string {
	if i18n.Current() == i18n.EnUS {
		return en
	}
	return zh
}

func (a *App) styleRepo() *styleRepoState {
	if v, ok := styleRepoStates.Load(a); ok {
		return v.(*styleRepoState)
	}
	st := &styleRepoState{
		query:        ui.NewSignal(""),
		entries:      ui.NewSignalFunc([]cite.RepoEntry(nil), nil),
		loading:      ui.NewSignal(false),
		loadErr:      ui.NewSignal(""),
		selSlug:      ui.NewSignal(""),
		previewBusy:  ui.NewSignal(false),
		previewErr:   ui.NewSignal(""),
		previewTitle: ui.NewSignal(""),
		previewCit:   ui.NewSignal(""),
		previewBib:   ui.NewSignal(""),
		statusMsg:    ui.NewSignal(""),
		installedRev: ui.NewSignal(0),
	}
	actual, _ := styleRepoStates.LoadOrStore(a, st)
	return actual.(*styleRepoState)
}

func (a *App) setStyleRepoClient(client *cite.RepoClient) {
	st := a.styleRepo()
	st.mu.Lock()
	st.client = client
	st.loaded = false
	st.mu.Unlock()
}

func (a *App) styleRepoClient() *cite.RepoClient {
	st := a.styleRepo()
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.client == nil {
		cachePath := ""
		if a.dir != "" {
			cachePath = filepath.Join(a.dir, "csl-style-index.json")
		}
		st.client = cite.NewRepoClient(cachePath)
	}
	return st.client
}

func (a *App) syncStyleRepoUI(fn func()) {
	st := a.styleRepo()
	st.mu.Lock()
	win := st.win
	uiCtx := st.uiCtx
	st.mu.Unlock()
	if win != nil {
		win.Update(fn)
		return
	}
	if uiCtx != nil {
		uiCtx.Post(fn)
		return
	}
	a.syncUI(fn)
}

func (a *App) openStyleRepo() {
	st := a.styleRepo()
	a.loadStyleRepoIndex(false)
	st.mu.Lock()
	win := st.win
	st.mu.Unlock()
	if win != nil {
		win.Show()
		win.Focus()
		return
	}
	parent := a.settingsWin
	if parent == nil {
		parent = a.win
	}
	if parent == nil {
		return
	}
	opts := mygo.WindowOptions{
		Title:     styleRepoText("在线获取更多样式", "Get Additional Styles"),
		Width:     820,
		Height:    580,
		MinWidth:  680,
		MinHeight: 460,
		Modal:     true,
		Parent:    parent,
		Content:   ui.View(a.styleRepoView),
	}
	w := mygo.NewWindow(opts)
	st.mu.Lock()
	st.win = w
	st.mu.Unlock()
	w.OnClosed(func() {
		st.mu.Lock()
		if st.win == w {
			st.win = nil
		}
		st.mu.Unlock()
	})
	w.Show()
	w.Focus()
}

func (a *App) closeStyleRepo() {
	st := a.styleRepo()
	st.mu.Lock()
	win := st.win
	st.mu.Unlock()
	if win != nil {
		win.Close()
	}
}

func (a *App) loadStyleRepoIndex(force bool) {
	st := a.styleRepo()
	st.mu.Lock()
	if st.loading.Peek() {
		st.mu.Unlock()
		return
	}
	if !force && st.loaded {
		st.mu.Unlock()
		return
	}
	st.loaded = true
	st.mu.Unlock()

	st.loading.Set(true)
	st.loadErr.Set("")
	client := a.styleRepoClient()
	go func() {
		ctx := context.Background()
		var (
			entries []cite.RepoEntry
			err     error
		)
		if force {
			entries, err = client.RefreshIndex(ctx)
		} else {
			entries, err = client.FetchIndex(ctx)
		}
		a.syncStyleRepoUI(func() {
			st.loading.Set(false)
			if err != nil {
				st.loadErr.Set(err.Error())
				return
			}
			st.loadErr.Set("")
			st.entries.Set(entries)
		})
	}()
}

func (a *App) loadStyleRepoPreview(slug string) {
	st := a.styleRepo()
	slug = strings.TrimSpace(slug)
	seq := st.previewSeq.Add(1)
	if slug == "" {
		st.mu.Lock()
		st.previewSlug = ""
		st.previewStyle = nil
		st.mu.Unlock()
		st.previewBusy.Set(false)
		st.previewErr.Set("")
		st.previewTitle.Set("")
		st.previewCit.Set("")
		st.previewBib.Set("")
		return
	}

	title := slug
	for _, e := range st.entries.Peek() {
		if e.Slug == slug {
			title = e.Title
			break
		}
	}
	st.mu.Lock()
	st.previewSlug = slug
	st.previewStyle = nil
	st.mu.Unlock()
	st.previewTitle.Set(title)
	st.previewBusy.Set(true)
	st.previewErr.Set("")
	st.previewCit.Set("")
	st.previewBib.Set("")
	st.statusMsg.Set("")

	client := a.styleRepoClient()
	go func() {
		ctx := context.Background()
		raw, parsed, err := client.FetchStyleXML(ctx, slug)
		if seq != st.previewSeq.Load() {
			return
		}
		if err != nil {
			a.syncStyleRepoUI(func() {
				if seq != st.previewSeq.Load() {
					return
				}
				st.previewBusy.Set(false)
				st.previewErr.Set(err.Error())
			})
			return
		}
		preview, err := cite.PreviewStyle(raw, "")
		if seq != st.previewSeq.Load() {
			return
		}
		a.syncStyleRepoUI(func() {
			if seq != st.previewSeq.Load() {
				return
			}
			st.previewBusy.Set(false)
			if err != nil {
				st.previewErr.Set(err.Error())
				return
			}
			st.mu.Lock()
			st.previewSlug = slug
			st.previewStyle = parsed
			st.mu.Unlock()
			st.previewTitle.Set(parsed.Title)
			st.previewCit.Set(preview.Citation)
			st.previewBib.Set(preview.Bibliography)
		})
	}()
}

func (a *App) installedStyleLookup() (map[string]bool, map[string]bool, map[string]bool) {
	byID := map[string]bool{}
	byFile := map[string]bool{}
	byTitle := map[string]bool{}
	if a.st == nil {
		return byID, byFile, byTitle
	}
	list, err := a.st.List(context.Background())
	if err != nil {
		return byID, byFile, byTitle
	}
	for _, s := range list {
		byID[s.ID] = true
		if s.FileName != "" {
			byFile[strings.ToLower(s.FileName)] = true
		}
		if s.Title != "" {
			byTitle[strings.ToLower(s.Title)] = true
		}
	}
	return byID, byFile, byTitle
}

func (a *App) isRepoStyleInstalled(slug, title string, style *cite.Style, byID, byFile, byTitle map[string]bool) bool {
	if style != nil && byID[style.ID] {
		return true
	}
	if slug != "" && byFile[strings.ToLower(slug+".csl")] {
		return true
	}
	if title != "" && byTitle[strings.ToLower(title)] {
		return true
	}
	return false
}

func (a *App) installSelectedRepoStyle() {
	st := a.styleRepo()
	slug := strings.TrimSpace(st.selSlug.Peek())
	if slug == "" {
		return
	}
	st.mu.Lock()
	parsed := st.previewStyle
	parsedSlug := st.previewSlug
	st.mu.Unlock()

	if parsed == nil || parsedSlug != slug {
		var err error
		_, parsed, err = a.styleRepoClient().FetchStyleXML(context.Background(), slug)
		if err != nil {
			st.statusMsg.Set(err.Error())
			return
		}
	}
	if parsed.IsDependent() {
		if _, err := a.st.Get(context.Background(), parsed.Parent); err != nil {
			st.statusMsg.Set(styleRepoText("该衍生样式依赖未安装的父样式", "Dependent style requires missing parent style"))
			return
		}
	}
	ctx := context.Background()
	filePath := slug + ".csl"
	plan := &styleInstallPlan{
		style:    parsed,
		path:     filePath,
		existing: a.existingStyle(ctx, parsed, filePath),
	}
	if err := a.applyStyleInstall(ctx, plan); err != nil {
		st.statusMsg.Set(err.Error())
		return
	}
	bumpRev(st.installedRev)
	msg := styleRepoText("已安装样式：", "Installed style: ") + parsed.Title
	st.statusMsg.Set(msg)
	a.setSig().styleMsg.Set(msg)
}

func (a *App) styleRepoView() {
	a.useTheme()
	a.langScope(func() {
		st := a.styleRepo()
		c := ui.Current()
		st.mu.Lock()
		st.uiCtx = c
		st.mu.Unlock()
		if c != nil {
			c.Post(func() { a.loadStyleRepoIndex(false) })
		} else {
			a.loadStyleRepoIndex(false)
		}

		ui.Shortcut(0, ui.KeyEscape, a.closeStyleRepo)
		ui.Watch(st.selSlug.Get, func(now, _ string) {
			a.loadStyleRepoPreview(now)
		})

		rowsMemo := ui.NewMemoFunc(func() []styleRepoRow {
			entries := st.entries.Get()
			query := st.query.Get()
			st.installedRev.Get()
			a.setSig().styles.Get()
			byID, byFile, byTitle := a.installedStyleLookup()
			matched := cite.SearchStyles(entries, query, styleRepoResultLimit)
			out := make([]styleRepoRow, len(matched))
			for i, e := range matched {
				out[i] = styleRepoRow{
					slug:      e.Slug,
					title:     e.Title,
					installed: a.isRepoStyleInstalled(e.Slug, e.Title, nil, byID, byFile, byTitle),
				}
			}
			return out
		}, slices.Equal[[]styleRepoRow])

		selectedInstalled := ui.NewMemo(func() bool {
			slug := st.selSlug.Get()
			title := st.previewTitle.Get()
			st.installedRev.Get()
			a.setSig().styles.Get()
			if slug == "" {
				return false
			}
			st.mu.Lock()
			var parsed *cite.Style
			if st.previewSlug == slug {
				parsed = st.previewStyle
			}
			st.mu.Unlock()
			byID, byFile, byTitle := a.installedStyleLookup()
			return a.isRepoStyleInstalled(slug, title, parsed, byID, byFile, byTitle)
		})

		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background), s.Padding(spaceInset, spaceEdge), s.Gap(spacePair)).Children(func() {
			a.styleRepoHeader(st, rowsMemo)
			a.styleRepoSearchRow(st, rowsMemo)
			ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Gap(spaceInset), s.Align(s.Stretch)).Children(func() {
				a.styleRepoListPane(st, rowsMemo)
				a.styleRepoPreviewPane(st, selectedInstalled)
			})
			a.styleRepoFooter(st)
		})
	})
}

func (a *App) styleRepoHeader(st *styleRepoState, rowsMemo *ui.Memo[[]styleRepoRow]) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceGroup)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(spaceTight)).Children(func() {
			ui.Text(styleRepoText("在线获取更多样式", "Get Additional Styles")).
				Style(s.Font(settingsTitleFont), s.FontSize(19), s.FontWeight(600), s.LineHeight(1.25))
			ui.Text(styleRepoText("从 Citation Style Language 公共样式库搜索、实时预览并一键安装。", "Search, preview, and install styles from the Citation Style Language repository.")).
				Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		})
		ui.Button(styleRepoText("刷新", "Refresh")).Disabled(st.loading.Get).OnClick(func() {
			a.loadStyleRepoIndex(true)
		})
	})
}

func (a *App) styleRepoSearchRow(st *styleRepoState, rowsMemo *ui.Memo[[]styleRepoRow]) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceGroup)).Children(func() {
		ui.SearchField(st.query).
			Placeholder(styleRepoText("搜索样式名称或标识（如 apa、ieee、gb-t-7714）", "Search styles by title or slug (e.g. apa, ieee)")).
			Label(styleRepoText("搜索样式", "Search styles")).
			Style(s.Grow(1), s.Height(34), s.Radius(8), s.FontSize(13),
				s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
		ui.Text(func() string {
			total := len(st.entries.Get())
			shown := len(rowsMemo.Get())
			if total == 0 {
				return ""
			}
			if shown == total {
				return styleRepoText("共 ", "") + itoa(total) + styleRepoText(" 个样式", " styles")
			}
			return itoa(shown) + " / " + itoa(total)
		}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
	})
}

func (a *App) styleRepoListPane(st *styleRepoState, rowsMemo *ui.Memo[[]styleRepoRow]) {
	cardLook := s.Of(s.Width(310), s.NoShrink(true), s.Height(s.Fill), s.Background(s.Palette.Surface),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(10), s.Overflow(s.Clip))
	ui.Column().Style(cardLook).Children(func() {
		ui.DynamicOn(func() string {
			if st.loading.Get() && len(st.entries.Get()) == 0 {
				return "loading"
			}
			if st.loadErr.Get() != "" && len(st.entries.Get()) == 0 {
				return "error"
			}
			if len(rowsMemo.Get()) == 0 {
				return "empty"
			}
			return "list"
		}, func(mode string) {
			switch mode {
			case "loading":
				styleRepoCenteredMessage(styleRepoText("正在加载样式索引…", "Loading style index…"), s.Palette.TextMuted)
			case "error":
				ui.Column().Style(s.Grow(1), s.Justify(s.Center), s.Align(s.Center), s.Padding(spaceInset), s.Gap(spaceGroup)).Children(func() {
					ui.Text(st.loadErr.Peek()).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
					ui.Button(styleRepoText("重试", "Retry")).OnClick(func() { a.loadStyleRepoIndex(true) })
				})
			case "empty":
				styleRepoCenteredMessage(styleRepoText("没有匹配的样式", "No matching styles"), s.Palette.TextMuted)
			default:
				list := ui.List(rowsMemo, func(r styleRepoRow) string { return r.slug }, func(r styleRepoRow, _ ui.ListRow) {
					ui.Column().Style(s.Width(s.Fill)).Children(func() {
						ui.Row().Style(s.Padding(spaceGroup, spacePair), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
							ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(spaceTight)).Children(func() {
								ui.Text(r.title).Style(s.FontSize(13), s.TextColor(s.Palette.Text), s.SingleLine(true))
								if r.slug != r.title {
									ui.Text(r.slug).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
								}
							})
							if r.installed {
								settingsStyleBadge(styleRepoText("已安装", "Installed"))
							}
						})
						a.settingsRowSep()
					})
				}).Select(st.selSlug).SelectionColor(wordDlgRowSel).SelectionTextColor(s.Palette.Text).
					RowStyle(s.Radius(0)).RowLabel(func(r styleRepoRow) string { return r.title })
				list.Style(s.Grow(1))
			}
		})
	})
}

func (a *App) styleRepoPreviewPane(st *styleRepoState, selectedInstalled *ui.Memo[bool]) {
	cardLook := s.Of(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Background(s.Palette.Surface),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(10), s.Padding(spaceInset), s.Gap(spacePair))
	ui.Column().Style(cardLook).Children(func() {
		ui.DynamicOn(func() string {
			if st.selSlug.Get() == "" {
				return "none"
			}
			return "selected"
		}, func(mode string) {
			if mode == "none" {
				styleRepoCenteredMessage(styleRepoText("选择左侧样式查看引文与参考文献表预览", "Select a style to preview citation and bibliography"), s.Palette.TextMuted)
				return
			}
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceGroup)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(spaceTight)).Children(func() {
					ui.Text(func() string {
						if t := st.previewTitle.Get(); t != "" {
							return t
						}
						return st.selSlug.Get()
					}).Style(s.FontSize(15), s.FontWeight(600), s.SingleLine(true))
					ui.Text(func() string { return st.selSlug.Get() + ".csl" }).
						Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				})
				ui.Show(selectedInstalled.Get, func() {
					settingsStyleBadge(styleRepoText("已安装", "Installed"))
				})
				ui.DynamicOn(selectedInstalled.Get, func(installed bool) {
					label := styleRepoText("安装", "Install")
					if installed {
						label = styleRepoText("重新安装", "Reinstall")
					}
					ui.PrimaryButton(label).Disabled(st.previewBusy.Get).OnClick(a.installSelectedRepoStyle)
				})
			})

			a.settingsRowSep()

			ui.DynamicOn(func() string {
				if st.previewBusy.Get() {
					return "busy"
				}
				if st.previewErr.Get() != "" {
					return "err"
				}
				return "ready"
			}, func(state string) {
				switch state {
				case "busy":
					styleRepoCenteredMessage(styleRepoText("正在加载并渲染预览…", "Loading style preview…"), s.Palette.TextMuted)
				case "err":
					styleRepoCenteredMessage(st.previewErr.Peek(), s.Palette.Danger)
				default:
					ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Gap(spacePair)).Children(func() {
						styleRepoPreviewBlock(styleRepoText("文内引文", "Citation"), func() string { return st.previewCit.Get() })
						styleRepoPreviewBlock(styleRepoText("参考文献表", "Bibliography"), func() string { return st.previewBib.Get() })
					})
				}
			})
		})
	})
}

func styleRepoPreviewBlock(heading string, textFn func() string) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(spaceGroup)).Children(func() {
		ui.Text(heading).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(s.Palette.TextMuted))
		ui.Box().Style(s.Width(s.Fill), s.Padding(spacePair), s.Radius(8), s.Background(s.Palette.Background),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
			ui.Text(textFn).Selectable().Style(s.FontSize(12.5), s.LineHeight(1.5), s.Width(s.Fill))
		})
	})
}

func (a *App) styleRepoFooter(st *styleRepoState) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceGroup)).Children(func() {
		ui.Text(func() string { return st.statusMsg.Get() }).
			Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
		ui.Button(styleRepoText("关闭", "Close")).OnClick(a.closeStyleRepo)
	})
}

func styleRepoCenteredMessage(msg string, color s.Color) {
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Justify(s.Center), s.Align(s.Center), s.Padding(spaceInset)).Children(func() {
		ui.Text(msg).Style(s.FontSize(12.5), s.TextColor(color))
	})
}

var _ = icons.Get
