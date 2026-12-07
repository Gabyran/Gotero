package app

import (
	"regexp"
	"strconv"
	"strings"
	"sync"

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

type whatsNewState struct {
	open        bool
	manual      bool
	prevVersion string
	version     string
	date        string
	notes       string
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
	a.whatsNew = whatsNewState{
		open:        true,
		manual:      false,
		prevVersion: lastSeen,
		version:     cur,
		date:        rel.Date,
		notes:       rel.Notes,
	}
	a.invalidate()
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
	a.whatsNew = whatsNewState{
		open:    true,
		manual:  true,
		version: rel.Version,
		date:    rel.Date,
		notes:   rel.Notes,
	}
	if a.win != nil {
		a.win.Show()
		a.win.Focus()
	}
	a.invalidate()
}

// whatsNewModal 渲染更新完成后的开屏 Changelog 弹层（方案 A：底部社区条，严格原生 mygo 控件）。
func (a *App) whatsNewModal(c *ui.Context) {
	t := c.Theme()
	m := margin(t)
	w, h := c.Size()
	modalW := min(float32(560), max(float32(360), w-48))
	modalH := min(float32(610), max(float32(340), h-56))
	notesMaxH := max(float32(140), modalH-276)

	shadowCol := ui.RGBA(17, 19, 24, 0.24)
	if t.Dark {
		shadowCol = ui.RGBA(0, 0, 0, 0.55)
	}

	ver := formatUpdateVersion(a.whatsNew.version)
	if ver == "" {
		ver = formatUpdateVersion(a.currentAppVersion())
	}
	prevVer := formatUpdateVersion(a.whatsNew.prevVersion)

	title := trf("已更新至 %s", ver)
	if a.whatsNew.manual {
		title = trf("%s 更新日志", ver)
	}
	primaryLabel := tr("开始使用")
	if a.whatsNew.manual {
		primaryLabel = tr("关闭")
	}

	marginDialog(c, &a.whatsNew.open, motionDimAlpha, func(_, panel ui.Element) {
		panel.Width(modalW).MaxHeight(modalH).Padding(0).Gap(0).Radius(12).
			Background(t.Background).Border(1, m.SeparatorStrong).
			Shadow(0, 12, 32, 0, shadowCol).Label(title)

		ui.Column(c).FillWidth().Children(func() {
			// 1. Header：官方 Gotero 图标 + 宋体标题 + 「已更新」徽章 + 版本跃迁行 + 关闭按钮
			ui.Row(c).FillWidth().Padding(18, 20, 14, 20).Gap(12).AlignItems(ui.Start).
				BorderWidth(0, 0, 1, 0).BorderColor(m.Separator).Children(func() {
				ui.Image(c, goteroAppIconBitmap()).Size(44, 44).Radius(10).Fit(ui.Contain).Shrink(0).Label("gotero")

				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, title).Font(settingsTitleFont).FontSize(17).FontWeight(600).LineHeight(1.25).TextColor(t.Text).SingleLine()
						if !a.whatsNew.manual {
							ui.Box(c).Padding(2, 7).Radius(999).Background(m.OK.Alpha(0.12)).Border(1, m.OK.Alpha(0.30)).Children(func() {
								ui.Text(c, tr("已更新")).FontSize(10.5).FontWeight(500).TextColor(m.OK).SingleLine()
							})
						}
					})

					ui.Row(c).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
						if prevVer != "" && ver != "" {
							ui.Text(c, prevVer).FontSize(12).TextColor(m.InkTertiary).Strikethrough().SingleLine()
							ui.Text(c, "→").FontSize(12).TextColor(m.InkTertiary).SingleLine()
							ui.Text(c, ver).FontSize(12).FontWeight(600).TextColor(m.OK).SingleLine()
						} else if ver != "" {
							ui.Text(c, ver).FontSize(12).FontWeight(600).TextColor(t.Accent).SingleLine()
						}
						if a.whatsNew.date != "" {
							ui.Text(c, "·").FontSize(12).TextColor(m.InkTertiary).SingleLine()
							ui.Text(c, trf("%s 发布", a.whatsNew.date)).FontSize(12).TextColor(t.TextMuted).SingleLine()
						}
					})
				})

				closeBtn := ui.ButtonBase(c.Key("whats-new-close")).Padding(4).Radius(6).Label(tr("关闭")).Tooltip(tr("关闭"))
				if closeBtn.Hovered() {
					closeBtn.Background(t.SurfaceHover)
				}
				closeBtn.Children(func() {
					ui.Icon(c, icons.Get("x")).FontSize(14).TextColor(t.TextMuted)
				})
				if closeBtn.Clicked() {
					a.whatsNew.open = false
				}
			})

			// 2. Body：结构化更新日志 + 底部社区支持条（Star / 提 Issue）
			ui.Column(c).FillWidth().Padding(14, 20, 14, 20).Gap(11).Children(func() {
				renderUpdateChangelog(c, "whats-new-cl", a.whatsNew.notes, notesMaxH)

				ui.Row(c).FillWidth().Padding(9, 12).Gap(12).Radius(9).AlignItems(ui.Center).
					Background(m.Margin).Border(1, m.Separator).Children(func() {
					ui.Text(c, tr("Gotero 开源免费，欢迎支持或反馈")).FontSize(12.5).TextColor(m.InkSecondary).Grow(1).Shrink(1).MinWidth(0)

					ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
						if whatsNewCommunityButton(c, "whats-new-star", "star", m.Warn, tr("给个 Star"), goteroRepoURL).Clicked() {
							a.openInBrowser(goteroRepoURL)
						}
						if whatsNewCommunityButton(c, "whats-new-issue", "message-square-text", m.InkSecondary, tr("提 Issue"), goteroIssuesURL).Clicked() {
							a.openInBrowser(goteroIssuesURL)
						}
					})
				})
			})

			// 3. Footer：左侧完整更新日志外链，右侧开始使用
			ui.Row(c).FillWidth().Padding(12, 20, 14, 20).Gap(8).AlignItems(ui.Center).
				Background(m.Margin).BorderWidth(1, 0, 0, 0).BorderColor(m.Separator).Children(func() {
				relBtn := ui.ButtonBase(c.Key("whats-new-releases")).Height(26).Padding(0, 8).Gap(4).Radius(6).
					AlignItems(ui.Center).Justify(ui.Center).Label(tr("完整更新日志")).Tooltip(goteroReleasesURL)
				relFg := t.TextMuted
				if relBtn.Hovered() {
					relBtn.Background(t.SurfaceHover)
					relFg = t.Text
				}
				hoverFade(relBtn, relBtn.Hovered())
				relBtn.Children(func() {
					ui.Text(c, tr("完整更新日志")).FontSize(12).FontWeight(500).TextColor(relFg).SingleLine()
					ui.Icon(c, icons.Get("arrow-up-right")).FontSize(12).TextColor(relFg).Shrink(0)
				})
				if relBtn.Clicked() {
					a.openInBrowser(goteroReleasesURL)
				}

				ui.Spacer(c)

				if ui.PrimaryButton(c.Key("whats-new-start"), primaryLabel).Clicked() {
					a.whatsNew.open = false
				}
			})
		})
	})
}

func whatsNewCommunityButton(c *ui.Context, key, iconName string, iconCol ui.Color, label, tooltip string) ui.Element {
	t := c.Theme()
	b := ui.Button(c.Key(key), "").Height(28).Padding(0, 11).Gap(6).Radius(6).
		AlignItems(ui.Center).Justify(ui.Center).Shrink(0).
		Label(label).Tooltip(tooltip)
	b.Children(func() {
		ui.Icon(c, icons.Get(iconName)).FontSize(13).TextColor(iconCol).Shrink(0)
		ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(t.Text).SingleLine()
	})
	return b
}
