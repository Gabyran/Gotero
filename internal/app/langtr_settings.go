package app

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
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
		svc, err := langtr.New(langtr.Options{
			Provider: langtr.Provider(kind),
			Cred:     a.trCredential(kind),
			Client:   a.langtr.client,
		})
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

	a.settingsHead(c, tr("翻译"), tr("划词翻译和条目的标题、摘要译文都用这里选的服务。选中的文字只发给这一家。"))

	trOn := a.translateOn()
	vocabOn := a.vocabOn()
	a.settingsCard(c, func() {
		if a.settingsSwitchRow(c, "tr.on", tr("启用划词与条目翻译"), tr("关闭后隐藏阅读器翻译入口和条目详情里的标题、摘要翻译按钮"), &trOn) {
			a.setTranslateOn(trOn)
		}
		a.settingsRowSep(c)
		if a.settingsSwitchRow(c, "vocab.on", tr("启用生词本"), tr("关闭后隐藏主工具栏的生词本图标和划词弹窗里的「加入生词本」"), &vocabOn) {
			a.setVocabOn(vocabOn)
		}
	})
	if !trOn {
		return
	}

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
			ui.Row(c).AlignItems(ui.Center).Gap(10).Padding(9, 14).MinHeight(40).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Grow(1).MinWidth(0).Children(func() {
					if s.busy && s.msgFor == curSvc.Kind {
						ui.Text(c, tr("正在连接…")).FontSize(settingsRowDesc).TextColor(t.TextMuted)
					} else if s.msgFor == curSvc.Kind && s.msg != "" {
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
					Disabled(s.busy).
					Clicked() {
					a.trTestService(curSvc.Kind)
				}
			})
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
}
