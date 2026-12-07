//go:build mygo_v0_pending

package app

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/aichat"
	"gotero/internal/aiicons"
	"gotero/internal/icons"
	"gotero/internal/langtr"
)

const trTestText = "Hola, ¿cómo estás?"

func trServiceByName(name string) trService {
	for _, s := range trServices {
		if s.Name == name || tr(s.Name) == name {
			return s
		}
	}
	return trServices[0]
}

func trTargetFromName(name string) string {
	for _, t := range langtr.Targets() {
		if t.Name == name || tr(t.Name) == name {
			return t.Code
		}
	}
	return trDefaultTo
}

func (a *App) trSettingsLoad() {
	s := &a.langtr
	if s.loaded {
		return
	}
	s.loaded = true
	s.svcChoice = tr(trServiceByKind(a.st.Pref(prefTrSvc, trDefaultSvc)).Name)
	s.toChoice = tr(langtr.TargetName(a.trTarget()))
	s.auto = a.trAuto()
	s.inputs = map[string]*string{}
	for _, svc := range trServices {
		for _, f := range svc.Fields {
			v := a.st.Pref(trPrefKey(svc.Kind, f.Key), "")
			s.inputs[trPrefKey(svc.Kind, f.Key)] = &v
		}
	}
}

func (a *App) trSaveInputs(kind string) {
	for _, f := range trServiceByKind(kind).Fields {
		if p := a.langtr.inputs[trPrefKey(kind, f.Key)]; p != nil {
			if err := a.st.SetPref(trPrefKey(kind, f.Key), strings.TrimSpace(*p)); err != nil {
				a.setStatus(tr("密钥没存上"))
			}
		}
	}
	a.trReset()
}

func (a *App) trInvalidateSettings() {
	if a.settingsWin != nil {
		a.settingsWin.Update(func() {})
	}
}

func (a *App) trTestService(kind string) {
	s := &a.langtr
	if s.busy {
		return
	}
	s.busy = true
	s.msgFor = kind
	s.msg = tr("正在连接…")
	s.msgKind = 0
	a.trInvalidateSettings()
	a.trSaveInputs(kind)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		svc, _, err := a.trNewService(kind, a.langtr.client)
		if err == nil {
			var res langtr.Result
			res, err = langtr.NewEngine(svc).Translate(ctx, langtr.Request{Text: trTestText, From: "auto", To: a.trTarget()})
			if err == nil {
				err = nil
				a.onUI(func() {
					s.busy = false
					s.msg = tr("连上了，译文：") + res.Text
					s.msgKind = trMsgOK
					a.trInvalidateSettings()
				})
				return
			}
		}
		msg := err.Error()
		a.onUI(func() {
			s.busy = false
			s.msg = msg
			s.msgKind = trMsgBad
			a.trInvalidateSettings()
		})
	}()
}

func (a *App) trOpenImport() {
	before := map[string]bool{}
	for _, p := range a.aiProviders() {
		before[p.ID] = true
	}
	a.aiOpenImport(func(added int) {
		if added > 0 && a.st != nil {
			for _, p := range a.aiProviders() {
				if !before[p.ID] && p.Usable() {
					_ = a.st.SetPref(prefTrAIModel, aichat.Selection(p.ID, p.Models[0]))
					break
				}
			}
		}
		a.trReset()
		a.trInvalidateSettings()
	})
}

func (a *App) trTestRow(c *ui.Context, kind, svcName string, disabled bool) {
	t := c.Theme()
	s := &a.langtr
	ui.Row(c).AlignItems(ui.Center).Gap(10).Padding(9, 14).MinHeight(40).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Grow(1).MinWidth(0).Children(func() {
			if s.busy && s.msgFor == kind {
				ui.Text(c, tr("正在连接…")).FontSize(settingsRowDesc).TextColor(t.TextMuted)
			} else if s.msgFor == kind && s.msg != "" {
				switch s.msgKind {
				case trMsgOK:
					ui.Row(c).AlignItems(ui.Center).Gap(6).Grow(1).Children(func() {
						ui.Box(c).Size(7, 7).Radius(4).Background(t.Success).Shrink(0)
						ui.Text(c, s.msg).FontSize(settingsRowDesc).TextColor(t.Success).LineHeight(1.4).Grow(1)
					})
				case trMsgBad:
					ui.Text(c, s.msg).FontSize(settingsRowDesc).TextColor(t.Danger).LineHeight(1.4).Grow(1)
				default:
					ui.Text(c, s.msg).FontSize(settingsRowDesc).TextColor(t.TextMuted).LineHeight(1.4).Grow(1)
				}
			} else {
				ui.Text(c, tr("发一句话过去，看能不能连上")).FontSize(settingsRowDesc).TextColor(t.TextMuted)
			}
		})
		if ui.Button(c.Key("tr-test"), tr("试一下")).
			Label(trf("测试%s", svcName)).
			Disabled(s.busy || disabled).
			Clicked() {
			a.trTestService(kind)
		}
	})
}

func (a *App) trModelChip(c *ui.Context) {
	t := c.Theme()
	s := &a.langtr
	p, model, ok := a.trAIResolve()
	if !ok {
		return
	}
	b := ui.ButtonBase(c.Key("tr-ai-model")).Height(28).Padding(0, 8, 0, 7).Radius(6).Gap(6).AlignItems(ui.Center).Border(1, t.Border).Label(tr("换模型")).MaxWidth(220)
	if s.pickOpen {
		b.Background(t.SurfacePressed)
	} else if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	b.Children(func() {
		aiicons.Show(c, aiicons.For(p.ID, p.BaseURL, model), 14)
		ui.Text(c, model).FontSize(12.5).FontWeight(500).SingleLine().Shrink(1)
		ui.Icon(c, icons.Get("chevron-down")).FontSize(11).TextColor(t.TextMuted).Shrink(0)
	})
	if b.Clicked() {
		s.pickOpen = !s.pickOpen
		s.pickQ = ""
	}
	pref := func(key, def string) string {
		if a.st == nil {
			return def
		}
		return a.st.Pref(key, def)
	}
	env := aiPickEnv{
		key:       "tr",
		open:      &s.pickOpen,
		q:         &s.pickQ,
		rail:      &s.pickRail,
		providers: a.aiProviders(),
		favs:      aiFavoritesIn(pref),
		toggleFav: func(sel string) {
			if a.st != nil {
				aiToggleFavoriteIn(a.st.Pref, a.st.SetPref, sel)
			}
		},
		pick: func(provider, m string) {
			if a.st != nil {
				_ = a.st.SetPref(prefTrAIModel, aichat.Selection(provider, m))
			}
			a.trReset()
			s.pickOpen = false
			a.trInvalidateSettings()
		},
		manage: a.openAISettings,
		wake:   a.trInvalidateSettings,
	}
	ui.PopoverBase(c, b, &s.pickOpen, func(panel ui.Element) {
		panel.Width(352).Background(t.Surface).Border(1, t.Border).Radius(11).Clip().
			Shadow(0, 10, 28, 0, ui.RGBA(17, 19, 24, 36)).
			Children(func() { aiPickerPanel(c, env, p.ID, model) })
	})
}

func (a *App) settingsTranslate(c *ui.Context) {
	t := c.Theme()
	a.trSettingsLoad()
	s := &a.langtr
	s.svcChoice = tr(trServiceByKind(a.st.Pref(prefTrSvc, trDefaultSvc)).Name)
	s.toChoice = tr(langtr.TargetName(a.trTarget()))
	s.auto = a.trAuto()

	curSvc := trServiceByName(s.svcChoice)
	svcDesc := ""
	if len(curSvc.Fields) == 0 {
		svcDesc = tr(curSvc.Note)
	}

	if !a.translateOn() {
		return
	}

	_, _, hasAI := a.trAIResolve()
	a.settingsCap(c, tr("用哪家翻"), func() {
		ui.Text(c, tr("选中的文字只发给这一家")).FontSize(12).TextColor(c.Theme().TextMuted)
		if curSvc.Kind == "ai" && hasAI {
			if ui.Button(c.Key("tr-ai-import"), tr("从其他工具导入…")).Clicked() {
				a.trOpenImport()
			}
		}
	})

	a.settingsCard(c, func() {
		a.settingsRow(c, tr("翻译服务"), svcDesc, func() {
			labels := make([]string, len(trServices))
			for i, svc := range trServices {
				labels[i] = tr(svc.Name)
			}
			if marginSelect(c.Key("tr-svc"), &s.svcChoice, labels).Label(tr("翻译服务")).Changed() {
				a.st.SetPref(prefTrSvc, trServiceByName(s.svcChoice).Kind)
				a.langtr.mu.Lock()
				a.langtr.kind = ""
				a.langtr.mu.Unlock()
				a.trReset()
			}
		})

		if curSvc.Kind == "ai" {
			a.settingsRowSep(c)
			desc := tr("用「AI 问答」里配好的模型服务，不用再填一遍密钥")
			if !hasAI {
				desc = tr("共用「AI 问答」里的模型服务")
			}
			a.settingsRow(c, tr("模型"), desc, func() {
				if hasAI {
					a.trModelChip(c)
					return
				}
				if ui.Button(c.Key("tr-ai-import-empty"), tr("从 magpie / CC Switch 导入…")).Clicked() {
					a.trOpenImport()
				}
				if ui.Button(c.Key("tr-ai-setup"), tr("去配置模型")).Clicked() {
					a.openAISettings()
				}
			})
		}

		if len(curSvc.Fields) > 0 {
			a.settingsRowSep(c)
			svcName := tr(curSvc.Name)
			ui.Column(c).FillWidth().Gap(14).Padding(12, 14).Children(func() {
				for i, f := range curSvc.Fields {
					p := s.inputs[trPrefKey(curSvc.Kind, f.Key)]
					if p == nil {
						continue
					}
					fLabel := tr(f.Label)
					fieldTitle := fLabel
					if len(curSvc.Fields) == 1 {
						fieldTitle = svcName + " " + fLabel
					}
					ui.Column(c).FillWidth().Gap(6).Children(func() {
						ui.Text(c, fieldTitle).FontSize(settingsRowLabel).FontWeight(500)
						in := ui.TextInput(c.Key("tr-field-"+curSvc.Kind+"-"+f.Key), p).
							FillWidth().
							Label(svcName + " " + fLabel)
						if f.Hint != "" {
							in.Placeholder(f.Hint)
						} else {
							in.Placeholder(fLabel)
						}
						if f.Password {
							in.Password()
						}
						if in.Changed() {
							a.trSaveInputs(curSvc.Kind)
						}
						if i == len(curSvc.Fields)-1 {
							note := tr("只存在这台电脑上。")
							if svcNote := tr(curSvc.Note); svcNote != "" {
								note = trf("%s。%s", svcNote, note)
							}
							ui.Text(c, note).FontSize(settingsRowDesc).TextColor(t.TextMuted).LineHeight(1.4)
						}
					})
				}
			})

			a.settingsRowSep(c)
			a.trTestRow(c, curSvc.Kind, svcName, false)
		}

		a.settingsRowSep(c)
		a.settingsRow(c, tr("翻成"), tr("原文语言自动识别"), func() {
			targets := langtr.Targets()
			labels := make([]string, len(targets))
			for i, tg := range targets {
				labels[i] = tr(tg.Name)
			}
			if marginSelect(c.Key("tr-to"), &s.toChoice, labels).Label(tr("翻成")).Changed() {
				a.st.SetPref(prefTrTo, trTargetFromName(s.toChoice))
				a.trReset()
			}
		})

		a.settingsRowSep(c)
		if a.settingsSwitchRow(c, "tr-auto", tr("选中文字后自动翻译"), "", &s.auto) {
			a.setBoolPref(prefTrAuto, s.auto)
		}
	})
	a.aiImportDialog(c)
}
