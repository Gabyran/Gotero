package app

import (
	"fmt"
	"slices"
	"strings"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
)

const configMaskedValue = "••••••"

type configPrefEntry struct {
	Key       string
	Value     string
	Sensitive bool
}

type configEditorSelKey struct {
	key string
	rev int
}

type configEditorState struct {
	open         *ui.Signal[bool]
	riskAccepted *ui.Signal[bool]
	query        *ui.Signal[string]
	entries      *ui.Signal[[]configPrefEntry]
	selKey       *ui.Signal[string]
	addKey       *ui.Signal[string]
	addVal       *ui.Signal[string]
	errMsg       *ui.Signal[string]
	infoMsg      *ui.Signal[string]
	rev          *ui.Signal[int]
	dirty        bool
}

var configEditorStates sync.Map

func configEditorText(zh, en string) string {
	if i18n.Current() == i18n.EnUS {
		return en
	}
	return zh
}

func isSensitivePrefKey(key string) bool {
	k := strings.ToLower(strings.TrimSpace(key))
	if k == "" {
		return false
	}
	protectedPrefixes := []string{
		"langtr.key.",
		"capture.pairedclients",
	}
	for _, p := range protectedPrefixes {
		if strings.HasPrefix(k, p) {
			return true
		}
	}
	protectedExact := map[string]bool{
		"ai.providers":            true,
		"sync.webdav.password":    true,
		"sync.webdav.username":    true,
		"sync.s3.accesskeyid":     true,
		"sync.s3.secretaccesskey": true,
		"jrank.easyscholarkey":    true,
		"search.googlebookskey":   true,
	}
	if protectedExact[k] {
		return true
	}
	protectedSubstrings := []string{
		"password",
		"passwd",
		"secret",
		"token",
		"apikey",
		"api_key",
		"api.key",
		"api-key",
		"auth",
		"credential",
		"privatekey",
		"private_key",
		"private-key",
		"accesskey",
		"access_key",
		"access-key",
	}
	for _, sub := range protectedSubstrings {
		if strings.Contains(k, sub) {
			return true
		}
	}
	parts := strings.FieldsFunc(k, func(r rune) bool {
		return r == '.' || r == '_' || r == '-' || r == '/' || r == ':'
	})
	for _, part := range parts {
		if part == "key" {
			return true
		}
	}
	return false
}

func filterConfigEntries(all []configPrefEntry, query string) []configPrefEntry {
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]configPrefEntry, 0, len(all))
	for _, e := range all {
		sensitive := e.Sensitive || isSensitivePrefKey(e.Key)
		val := e.Value
		if sensitive {
			val = configMaskedValue
		}
		if q != "" {
			keyMatch := strings.Contains(strings.ToLower(e.Key), q)
			valMatch := !sensitive && strings.Contains(strings.ToLower(val), q)
			if !keyMatch && !valMatch {
				continue
			}
		}
		out = append(out, configPrefEntry{
			Key:       e.Key,
			Value:     val,
			Sensitive: sensitive,
		})
	}
	slices.SortStableFunc(out, func(a, b configPrefEntry) int {
		return strings.Compare(a.Key, b.Key)
	})
	return out
}

func (a *App) configEditor() *configEditorState {
	if v, ok := configEditorStates.Load(a); ok {
		return v.(*configEditorState)
	}
	st := &configEditorState{
		open:         ui.NewSignal(false),
		riskAccepted: ui.NewSignal(false),
		query:        ui.NewSignal(""),
		entries:      ui.NewSignalFunc([]configPrefEntry(nil), nil),
		selKey:       ui.NewSignal(""),
		addKey:       ui.NewSignal(""),
		addVal:       ui.NewSignal(""),
		errMsg:       ui.NewSignal(""),
		infoMsg:      ui.NewSignal(""),
		rev:          ui.NewSignal(0),
	}
	actual, _ := configEditorStates.LoadOrStore(a, st)
	return actual.(*configEditorState)
}

func (st *configEditorState) findEntry(key string) (configPrefEntry, bool) {
	for _, e := range st.entries.Peek() {
		if e.Key == key {
			return e, true
		}
	}
	return configPrefEntry{}, false
}

func (a *App) reloadConfigEditorEntries(st *configEditorState) {
	if a.st == nil {
		st.entries.Set(nil)
		bumpRev(st.rev)
		return
	}
	r, err := a.st.Query(`SELECT k, v FROM prefs ORDER BY k ASC`)
	if err != nil {
		st.errMsg.Set(err.Error())
		return
	}
	entries := make([]configPrefEntry, 0, r.Len())
	for r.Next() {
		k := r.Str("k")
		v := r.Str("v")
		sens := isSensitivePrefKey(k)
		if sens {
			v = configMaskedValue
		}
		entries = append(entries, configPrefEntry{
			Key:       k,
			Value:     v,
			Sensitive: sens,
		})
	}
	st.entries.Set(entries)
	bumpRev(st.rev)
}

func (a *App) openConfigEditor() {
	st := a.configEditor()
	st.errMsg.Set("")
	st.infoMsg.Set("")
	a.reloadConfigEditorEntries(st)
	st.open.Set(true)
}

func (a *App) closeConfigEditor() {
	st := a.configEditor()
	st.open.Set(false)
	if st.dirty {
		st.dirty = false
		a.prefsChanged()
	}
}

func (a *App) acceptConfigEditorRisk() {
	st := a.configEditor()
	a.reloadConfigEditorEntries(st)
	st.riskAccepted.Set(true)
}

func (a *App) addConfigPref(key, val string) {
	st := a.configEditor()
	k := strings.TrimSpace(key)
	if k == "" {
		st.infoMsg.Set("")
		st.errMsg.Set(configEditorText("请输入偏好 key", "Please enter a preference key"))
		return
	}
	if isSensitivePrefKey(k) {
		st.infoMsg.Set("")
		st.errMsg.Set(configEditorText("敏感偏好键受保护，请在对应设置页修改", "Sensitive preference keys are protected; edit them in Settings"))
		return
	}
	if a.st == nil {
		return
	}
	if err := a.st.SetPref(k, val); err != nil {
		st.infoMsg.Set("")
		st.errMsg.Set(err.Error())
		return
	}
	st.dirty = true
	st.addKey.Set("")
	st.addVal.Set("")
	st.errMsg.Set("")
	st.infoMsg.Set(configEditorText("已新增 "+k, "Added "+k))
	a.reloadConfigEditorEntries(st)
	st.selKey.Set(k)
}

func (a *App) saveConfigPref(key, val string) {
	st := a.configEditor()
	k := strings.TrimSpace(key)
	if k == "" {
		return
	}
	if isSensitivePrefKey(k) {
		st.infoMsg.Set("")
		st.errMsg.Set(configEditorText("敏感偏好键受保护，请在对应设置页修改", "Sensitive preference keys are protected; edit them in Settings"))
		return
	}
	if a.st == nil {
		return
	}
	if err := a.st.SetPref(k, val); err != nil {
		st.infoMsg.Set("")
		st.errMsg.Set(err.Error())
		return
	}
	st.dirty = true
	st.errMsg.Set("")
	st.infoMsg.Set(configEditorText("已保存 "+k, "Saved "+k))
	a.reloadConfigEditorEntries(st)
	st.selKey.Set(k)
}

func (a *App) resetConfigPref(key string) {
	st := a.configEditor()
	k := strings.TrimSpace(key)
	if k == "" {
		return
	}
	if isSensitivePrefKey(k) {
		st.infoMsg.Set("")
		st.errMsg.Set(configEditorText("敏感偏好键受保护，请在对应设置页修改", "Sensitive preference keys are protected; edit them in Settings"))
		return
	}
	if a.st == nil {
		return
	}
	if err := a.st.Exec(`DELETE FROM prefs WHERE k=?`, k); err != nil {
		st.infoMsg.Set("")
		st.errMsg.Set(err.Error())
		return
	}
	st.dirty = true
	st.errMsg.Set("")
	st.infoMsg.Set(configEditorText("已重置 "+k, "Reset "+k))
	st.selKey.Set("")
	a.reloadConfigEditorEntries(st)
}

func (a *App) settingsConfigEditorCard() {
	a.settingsCap(configEditorText("高级配置", "Advanced Configuration"), nil)
	a.settingsCard(func() {
		a.settingsRow(
			configEditorText("配置编辑器", "Config Editor"),
			configEditorText("检视或修改底层偏好键值对；敏感密钥保持脱敏只读", "Inspect or edit raw preference key-value pairs; sensitive keys stay masked"),
			func() {
				ui.Button(configEditorText("配置编辑器…", "Config Editor…")).OnClick(a.openConfigEditor)
			},
		)
	})
	a.settingsConfigEditorDialog()
}

func (a *App) settingsConfigEditorDialog() {
	st := a.configEditor()
	marginModal(st.open, func() {
		ui.DynamicOn(st.riskAccepted.Get, func(accepted bool) {
			if !accepted {
				a.configEditorRiskView()
				return
			}
			a.configEditorMainView(st)
		})
	})
}

func (a *App) configEditorRiskView() {
	ui.Column().Style(s.Width(460), s.Gap(spacePair)).Children(func() {
		ui.Text(configEditorText("修改高级配置可能影响稳定性", "Changing advanced preferences may affect stability")).
			Style(s.FontSize(15), s.FontWeight(s.Bold))
		ui.Text(configEditorText(
			"修改底层偏好可能影响同步、阅读或插件稳定性；敏感凭据键已脱敏且仅支持在对应设置页修改。",
			"Modifying raw preferences may affect sync, reading, or plugin stability; sensitive credential keys remain masked and read-only.",
		)).Style(s.FontSize(12.5), s.LineHeight(1.45), s.TextColor(s.Palette.TextMuted))
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(spaceGroup), s.Padding(spaceTight, 0, 0, 0)).Children(func() {
			ui.Button(configEditorText("取消", "Cancel")).OnClick(a.closeConfigEditor)
			ui.PrimaryButton(configEditorText("接受风险并继续", "Accept the Risk and Continue")).OnClick(a.acceptConfigEditorRisk)
		})
	})
}

func (a *App) configEditorMainView(st *configEditorState) {
	rows := ui.NewMemoFunc(func() []configPrefEntry {
		return filterConfigEntries(st.entries.Get(), st.query.Get())
	}, slices.Equal[[]configPrefEntry])

	ui.Column().Style(s.Width(640), s.Height(500), s.Gap(spacePair)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceGroup)).Children(func() {
			ui.Text(configEditorText("配置编辑器", "Config Editor")).Style(s.FontSize(15), s.FontWeight(600), s.Grow(1))
			ui.Text(func() string {
				return fmt.Sprintf("%d", len(rows.Get()))
			}).Style(s.FontSize(12), s.FontFeatures("tnum"), s.TextColor(s.Palette.TextMuted))
			ui.Button(configEditorText("完成", "Done")).OnClick(a.closeConfigEditor)
		})

		ui.SearchField(st.query).
			Placeholder(configEditorText("搜索偏好 key 或值…", "Search preference keys or values…")).
			Label(configEditorText("搜索偏好", "Search preferences")).
			Style(s.Width(s.Fill), s.Height(32), s.Radius(8), s.FontSize(12.5),
				s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border))

		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceGroup)).Children(func() {
			ui.TextInput(st.addKey).
				Placeholder(configEditorText("新偏好 key", "New preference key")).
				Label(configEditorText("新增偏好键", "New preference key")).
				Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.FontSize(12.5))
			ui.TextInput(st.addVal).
				Placeholder(configEditorText("值", "Value")).
				Label(configEditorText("新增偏好值", "New preference value")).
				Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.FontSize(12.5))
			ui.Button(configEditorText("新增", "Add")).OnClick(func() {
				a.addConfigPref(st.addKey.Peek(), st.addVal.Peek())
			})
		})

		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(140), s.Background(s.Palette.Surface),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(8), s.Overflow(s.Clip)).Children(func() {
			ui.DynamicOn(func() bool { return len(rows.Get()) == 0 }, func(empty bool) {
				if empty {
					ui.Column().Style(s.Grow(1), s.Justify(s.Center), s.Align(s.Center), s.Padding(spaceInset)).Children(func() {
						ui.Text(configEditorText("没有匹配的偏好设置", "No matching preferences")).
							Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
					})
					return
				}
				list := ui.List(rows, func(e configPrefEntry) string { return e.Key }, func(e configPrefEntry, _ ui.ListRow) {
					ui.Column().Style(s.Width(s.Fill)).Children(func() {
						ui.Row().Style(s.Width(s.Fill), s.Height(34), s.Padding(0, spacePair), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
							ui.Text(e.Key).Style(s.FontSize(12.5), s.Font("monospace"), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0))
							if e.Sensitive {
								ui.Text(configMaskedValue).Style(s.FontSize(12.5), s.Font("monospace"), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.NoShrink(true))
								ui.Text(configEditorText("只读", "Read-only")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.NoShrink(true))
							} else {
								ui.Text(e.Value).Style(s.FontSize(12.5), s.Font("monospace"), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.MaxWidth(220))
							}
						})
						a.settingsRowSep()
					})
				}).Select(st.selKey).SelectionColor(wordDlgRowSel).SelectionTextColor(s.Palette.Text).
					RowStyle(s.Radius(0)).RowLabel(func(e configPrefEntry) string { return e.Key })
				list.Style(s.Grow(1))
			})
		})

		ui.Column().Style(s.Width(s.Fill), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Radius(8), s.Padding(spacePair, spacePair), s.Gap(spaceGroup), s.NoShrink(true)).Children(func() {
			ui.DynamicOn(func() configEditorSelKey {
				return configEditorSelKey{key: st.selKey.Get(), rev: st.rev.Get()}
			}, func(sel configEditorSelKey) {
				if sel.key == "" {
					ui.Text(configEditorText("选择一个偏好键以编辑或重置", "Select a preference key to edit or reset")).
						Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					return
				}
				entry, ok := st.findEntry(sel.key)
				if !ok {
					ui.Text(configEditorText("选择一个偏好键以编辑或重置", "Select a preference key to edit or reset")).
						Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					return
				}
				if entry.Sensitive || isSensitivePrefKey(entry.Key) {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceGroup)).Children(func() {
						ui.Text(entry.Key).Style(s.FontSize(12.5), s.Font("monospace"), s.FontWeight(600), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true))
						ui.Text(configMaskedValue).Style(s.FontSize(12.5), s.Font("monospace"), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
					})
					ui.Text(configEditorText("受保护的敏感偏好键：仅脱敏只读展示，请在对应设置页修改", "Protected sensitive preference: masked read-only; edit in its Settings section")).
						Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
					return
				}
				editVal := ui.NewSignal(entry.Value)
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceGroup)).Children(func() {
					ui.Text(entry.Key).Style(s.FontSize(12.5), s.Font("monospace"), s.FontWeight(600), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true))
				})
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceGroup)).Children(func() {
					ui.TextInput(editVal).
						Label(configEditorText("编辑偏好值", "Edit preference value")).
						Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.FontSize(12.5))
					ui.PrimaryButton(configEditorText("保存", "Save")).OnClick(func() {
						a.saveConfigPref(entry.Key, editVal.Peek())
					})
					ui.Button(configEditorText("重置", "Reset")).OnClick(func() {
						a.resetConfigPref(entry.Key)
					})
				})
			})
		})

		ui.Show(func() bool { return st.errMsg.Get() != "" || st.infoMsg.Get() != "" }, func() {
			ui.Text(func() string {
				if err := st.errMsg.Get(); err != "" {
					return err
				}
				return st.infoMsg.Get()
			}).Style(s.FontSize(11.5), s.TextColor(func() s.Color {
				if st.errMsg.Get() != "" {
					return s.Palette.Danger
				}
				return s.Palette.Success
			}))
		})
	})
}
