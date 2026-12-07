package app

import (
	"regexp"
	"strconv"
	"strings"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
)

const (
	prefUpdatesLastSeenVersion = "updates.lastSeenVersion"

	goteroRepoURL     = "https://github.com/Gabyran/gotero"
	goteroIssuesURL   = "https://github.com/Gabyran/gotero/issues"
	goteroReleasesURL = "https://github.com/Gabyran/gotero/releases"
)

var (
	embeddedChangelogMu sync.RWMutex
	embeddedChangelogMD string

	changelogHeadingRe = regexp.MustCompile(`^##\s+(?:\[([^\]]+)\]|([vV]?\d+\.\d+[^\s（(]*))`)
	changelogDateRe    = regexp.MustCompile(`\b(\d{4}-\d{2}-\d{2})\b`)
)

// SetEmbeddedChangelog 供入口包（package main）注入嵌入的根目录 CHANGELOG.md。
func SetEmbeddedChangelog(md string) {
	embeddedChangelogMu.Lock()
	embeddedChangelogMD = md
	embeddedChangelogMu.Unlock()
}

func embeddedChangelogMarkdown() string {
	embeddedChangelogMu.RLock()
	md := embeddedChangelogMD
	embeddedChangelogMu.RUnlock()
	return md
}

type changelogRelease struct {
	Version string
	Date    string
	Notes   string
}

type whatsNewSignals struct {
	open        *ui.Signal[bool]
	manual      *ui.Signal[bool]
	prevVersion *ui.Signal[string]
	version     *ui.Signal[string]
	date        *ui.Signal[string]
	notes       *ui.Signal[string]
}

type whatsNewState struct {
	open        bool
	manual      bool
	prevVersion string
	version     string
	date        string
	notes       string
}

func (a *App) whatsNewSig() *whatsNewSignals {
	a.whatsNewOnce.Do(func() {
		w := &a.whatsNew
		a.whatsNewSigs = &whatsNewSignals{
			open:        ui.NewSignal(w.open),
			manual:      ui.NewSignal(w.manual),
			prevVersion: ui.NewSignal(w.prevVersion),
			version:     ui.NewSignal(w.version),
			date:        ui.NewSignal(w.date),
			notes:       ui.NewSignal(w.notes),
		}
	})
	return a.whatsNewSigs
}

func (a *App) syncWhatsNewSignals() {
	ws := a.whatsNewSig()
	w := &a.whatsNew
	ws.open.Set(w.open)
	ws.manual.Set(w.manual)
	ws.prevVersion.Set(w.prevVersion)
	ws.version.Set(w.version)
	ws.date.Set(w.date)
	ws.notes.Set(w.notes)
}

func (a *App) currentAppVersion() string {
	if a != nil && a.versionFn != nil {
		return a.versionFn()
	}
	return appVersion()
}

// parseChangelogSections 解析 Keep-a-Changelog 格式的 ## [x.y.z] - YYYY-MM-DD 小节列表。
func parseChangelogSections(md string) []changelogRelease {
	if strings.TrimSpace(md) == "" {
		return nil
	}
	lines := strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n")
	var out []changelogRelease
	curIdx := -1
	var body []string

	flush := func() {
		if curIdx < 0 {
			return
		}
		out[curIdx].Notes = strings.TrimSpace(strings.Join(body, "\n"))
		body = nil
	}

	for _, line := range lines {
		if strings.HasPrefix(line, "## ") {
			flush()
			m := changelogHeadingRe.FindStringSubmatch(line)
			if len(m) == 0 {
				curIdx = -1
				continue
			}
			rawVer := m[1]
			if rawVer == "" {
				rawVer = m[2]
			}
			ver := normalizeUpdateVersion(rawVer)
			if ver == "" {
				curIdx = -1
				continue
			}
			date := ""
			if dm := changelogDateRe.FindStringSubmatch(line); len(dm) > 1 {
				date = dm[1]
			}
			out = append(out, changelogRelease{
				Version: ver,
				Date:    date,
			})
			curIdx = len(out) - 1
			continue
		}
		if curIdx >= 0 {
			body = append(body, line)
		}
	}
	flush()
	return out
}

func parseChangelogSection(md, targetVersion string) (changelogRelease, bool) {
	want := normalizeUpdateVersion(targetVersion)
	if want == "" {
		return changelogRelease{}, false
	}
	for _, rel := range parseChangelogSections(md) {
		if strings.EqualFold(rel.Version, want) {
			return rel, true
		}
	}
	return changelogRelease{}, false
}

func latestChangelogSection(md string) (changelogRelease, bool) {
	secs := parseChangelogSections(md)
	for _, rel := range secs {
		if strings.TrimSpace(rel.Notes) != "" {
			return rel, true
		}
	}
	if len(secs) > 0 {
		return secs[0], true
	}
	return changelogRelease{}, false
}

type parsedSemver struct {
	core [3]int
	pre  []string
}

func parseSemver(v string) (parsedSemver, bool) {
	v = normalizeUpdateVersion(v)
	if v == "" {
		return parsedSemver{}, false
	}
	if i := strings.IndexByte(v, '+'); i >= 0 {
		v = v[:i]
	}
	var prePart string
	if i := strings.IndexByte(v, '-'); i >= 0 {
		prePart = v[i+1:]
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return parsedSemver{}, false
	}
	var out parsedSemver
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return parsedSemver{}, false
		}
		out.core[i] = n
	}
	if prePart != "" {
		out.pre = strings.Split(prePart, ".")
	}
	return out, true
}

func compareSemver(a, b string) (int, bool) {
	sa, okA := parseSemver(a)
	sb, okB := parseSemver(b)
	if !okA || !okB {
		return 0, false
	}
	for i := 0; i < 3; i++ {
		if sa.core[i] != sb.core[i] {
			if sa.core[i] < sb.core[i] {
				return -1, true
			}
			return 1, true
		}
	}
	if len(sa.pre) == 0 && len(sb.pre) == 0 {
		return 0, true
	}
	if len(sa.pre) == 0 {
		return 1, true
	}
	if len(sb.pre) == 0 {
		return -1, true
	}
	for i := 0; i < len(sa.pre) && i < len(sb.pre); i++ {
		if sa.pre[i] == sb.pre[i] {
			continue
		}
		na, errA := strconv.Atoi(sa.pre[i])
		nb, errB := strconv.Atoi(sb.pre[i])
		switch {
		case errA == nil && errB == nil:
			if na < nb {
				return -1, true
			}
			return 1, true
		case errA == nil:
			return -1, true
		case errB == nil:
			return 1, true
		default:
			if sa.pre[i] < sb.pre[i] {
				return -1, true
			}
			return 1, true
		}
	}
	if len(sa.pre) < len(sb.pre) {
		return -1, true
	}
	if len(sa.pre) > len(sb.pre) {
		return 1, true
	}
	return 0, true
}

func isVersionUpgrade(prev, cur string) bool {
	cmp, ok := compareSemver(cur, prev)
	return ok && cmp > 0
}

// checkWhatsNewOnLaunch 在启动主窗口时检测是否刚从旧版本升级。
// 仅在存在旧版本号记录且当前版本高于旧版本、且本地嵌入的 CHANGELOG.md 含本版内容时弹出一次。
// 全新安装仅静默记录当前版本号，不弹出开屏。
func (a *App) checkWhatsNewOnLaunch() bool {
	if a == nil || a.st == nil {
		return false
	}
	cur := normalizeUpdateVersion(a.currentAppVersion())
	if cur == "" || isDevAppVersion(cur) {
		return false
	}
	lastSeen := normalizeUpdateVersion(a.st.Pref(prefUpdatesLastSeenVersion, ""))
	if lastSeen == "" {
		_ = a.st.SetPref(prefUpdatesLastSeenVersion, cur)
		return false
	}
	if strings.EqualFold(lastSeen, cur) {
		return false
	}
	_ = a.st.SetPref(prefUpdatesLastSeenVersion, cur)
	if !isVersionUpgrade(lastSeen, cur) {
		return false
	}
	rel, ok := parseChangelogSection(embeddedChangelogMarkdown(), cur)
	if !ok || strings.TrimSpace(rel.Notes) == "" {
		return false
	}
	a.whatsNew.open = true
	a.whatsNew.manual = false
	a.whatsNew.prevVersion = lastSeen
	a.whatsNew.version = cur
	a.whatsNew.date = rel.Date
	a.whatsNew.notes = rel.Notes
	a.syncUI(a.syncWhatsNewSignals)
	return true
}

// openWhatsNewManual 供「帮助 → 更新日志」与「关于 gotero」窗口手动复看本版更新日志。
func (a *App) openWhatsNewManual() {
	if a == nil {
		return
	}
	cur := normalizeUpdateVersion(a.currentAppVersion())
	md := embeddedChangelogMarkdown()
	rel, ok := parseChangelogSection(md, cur)
	if !ok || strings.TrimSpace(rel.Notes) == "" {
		if latest, hasLatest := latestChangelogSection(md); hasLatest {
			rel = latest
		} else {
			rel = changelogRelease{Version: cur}
		}
	}
	if rel.Version == "" {
		rel.Version = cur
	}
	a.updater().CloseChangelogModal()
	a.whatsNew.open = true
	a.whatsNew.manual = true
	a.whatsNew.prevVersion = ""
	a.whatsNew.version = rel.Version
	a.whatsNew.date = rel.Date
	a.whatsNew.notes = rel.Notes
	if a.win != nil {
		a.win.Show()
		a.win.Focus()
	}
	a.syncUI(a.syncWhatsNewSignals)
}

// whatsNewModal 渲染更新完成后的开屏 Changelog 弹层（方案 A：底部社区条，严格原生 mygo 控件）。
func (a *App) whatsNewModal() {
	c := ui.Current()
	size := c.Size()
	ws := a.whatsNewSig()
	ui.Watch(ws.open.Get, func(now, _ bool) {
		a.whatsNew.open = now
	})
	closeModal := func() {
		a.whatsNew.open = false
		ws.open.Set(false)
	}

	modalW := func() float32 { return min(float32(560), max(float32(360), size.Get().Width-48)) }
	modalH := func() float32 { return min(float32(610), max(float32(340), size.Get().Height-56)) }
	notesMaxH := func() float32 { return max(float32(140), modalH()-276) }

	ver := func() string {
		if v := formatUpdateVersion(ws.version.Get()); v != "" {
			return v
		}
		return formatUpdateVersion(a.currentAppVersion())
	}
	prevVer := func() string { return formatUpdateVersion(ws.prevVersion.Get()) }
	title := func() string {
		if ws.manual.Get() {
			return trf("%s 更新日志", ver())
		}
		return trf("已更新至 %s", ver())
	}
	primaryLabel := func() string {
		if ws.manual.Get() {
			return tr("关闭")
		}
		return tr("开始使用")
	}

	marginDialog(ws.open, motionDimAlpha, func(_, panel ui.Element) {
		panel.Style(updateModalLook, s.Width(modalW), s.MaxHeight(modalH)).Label(title)

		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			// 1. Header：官方 Gotero 图标 + 宋体标题 + 「已更新」徽章 + 版本跃迁行 + 关闭按钮
			ui.Row().Style(s.Width(s.Fill), s.Padding(18, 20, 14, 20), s.Gap(12), s.Align(s.Start),
				s.BorderWidth(0, 0, 1, 0), s.BorderColor(marginStyle.Separator)).Children(func() {
				ui.Image(goteroAppIconBitmap()).Fit(ui.Contain).Style(s.Width(44), s.Height(44), s.Radius(10), s.NoShrink(true)).Label("gotero")

				ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(4)).Children(func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text(title).Style(s.Font(settingsTitleFont), s.FontSize(17), s.FontWeight(600), s.LineHeight(1.25), s.TextColor(s.Palette.Text), s.SingleLine(true))
						ui.Show(func() bool { return !ws.manual.Get() }, func() {
							ui.Box().Style(s.Padding(2, 7), s.Radius(999), s.Background(marginStyle.OK.Alpha(0.12)),
								s.BorderWidth(1), s.BorderColor(marginStyle.OK.Alpha(0.30))).Children(func() {
								ui.Text(tr("已更新")).Style(updateBadgeText, s.FontWeight(500), s.TextColor(marginStyle.OK))
							})
						})
					})

					ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
						ui.Show(func() bool { return prevVer() != "" && ver() != "" }, func() {
							ui.Text(prevVer).Style(updateMetaText, s.TextColor(marginStyle.InkTertiary), s.Strikethrough(true))
							ui.Text("→").Style(updateMetaText, s.TextColor(marginStyle.InkTertiary))
							ui.Text(ver).Style(updateMetaText, s.FontWeight(600), s.TextColor(marginStyle.OK))
						}, func() {
							ui.Show(func() bool { return ver() != "" }, func() {
								ui.Text(ver).Style(updateMetaText, s.FontWeight(600), s.TextColor(s.Palette.Accent))
							})
						})
						ui.Show(func() bool { return ws.date.Get() != "" }, func() {
							ui.Text("·").Style(updateMetaText, s.TextColor(marginStyle.InkTertiary))
							ui.Text(func() string { return trf("%s 发布", ws.date.Get()) }).Style(updateMetaText, s.TextColor(s.Palette.TextMuted))
						})
					})
				})

				ui.ButtonBase().Key("whats-new-close").
					Style(s.Padding(4), s.Radius(6), s.TextColor(s.Palette.TextMuted), hoverFade(s.Background(s.Palette.SurfaceHover))).
					Label(tr("关闭")).Tooltip(tr("关闭")).OnClick(closeModal).Children(func() {
					ui.Icon(icons.Get("x")).Style(s.FontSize(14))
				})
			})

			// 2. Body：结构化更新日志 + 底部社区支持条（Star / 提 Issue）
			ui.Column().Style(s.Width(s.Fill), s.Padding(14, 20, 14, 20), s.Gap(11)).Children(func() {
				renderUpdateChangelog(ws.notes.Get, notesMaxH)

				ui.Row().Style(s.Width(s.Fill), s.Padding(9, 12), s.Gap(12), s.Radius(9), s.Align(s.Center),
					s.Background(marginStyle.Margin), s.BorderWidth(1), s.BorderColor(marginStyle.Separator)).Children(func() {
					ui.Text(tr("Gotero 开源免费，欢迎支持或反馈")).Style(s.FontSize(12.5), s.TextColor(marginStyle.InkSecondary), s.Grow(1), s.Shrink(1), s.MinWidth(0))

					ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
						whatsNewCommunityButton("whats-new-star", "star", marginStyle.Warn, tr("给个 Star"), goteroRepoURL, func() {
							a.openInBrowser(goteroRepoURL)
						})
						whatsNewCommunityButton("whats-new-issue", "message-square-text", marginStyle.InkSecondary, tr("提 Issue"), goteroIssuesURL, func() {
							a.openInBrowser(goteroIssuesURL)
						})
					})
				})
			})

			// 3. Footer：左侧完整更新日志外链，右侧开始使用
			ui.Row().Style(s.Width(s.Fill), s.Padding(12, 20, 14, 20), s.Gap(8), s.Align(s.Center),
				s.Background(marginStyle.Margin), s.BorderWidth(1, 0, 0, 0), s.BorderColor(marginStyle.Separator)).Children(func() {
				ui.ButtonBase().Key("whats-new-releases").
					Style(s.Height(26), s.Padding(0, 8), s.Gap(4), s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
						s.TextColor(s.Palette.TextMuted),
						hoverFade(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text))).
					Label(tr("完整更新日志")).Tooltip(goteroReleasesURL).
					OnClick(func() { a.openInBrowser(goteroReleasesURL) }).
					Children(func() {
						ui.Text(tr("完整更新日志")).Style(s.FontSize(12), s.FontWeight(500), s.SingleLine(true))
						ui.Icon(icons.Get("arrow-up-right")).Style(s.FontSize(12), s.NoShrink(true))
					})

				ui.Spacer()

				ui.PrimaryButton(primaryLabel).Key("whats-new-start").OnClick(closeModal)
			})
		})
	})
}

func whatsNewCommunityButton(key, iconName string, iconCol s.Color, label, tooltip string, onClick func()) {
	ui.Button("").Key(key).
		Style(s.Height(28), s.Padding(0, 11), s.Gap(6), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).
		Label(label).Tooltip(tooltip).OnClick(onClick).
		Children(func() {
			ui.Icon(icons.Get(iconName)).Style(s.FontSize(13), s.TextColor(iconCol), s.NoShrink(true))
			ui.Text(label).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(s.Palette.Text), s.SingleLine(true))
		})
}
