package app

import (
	"context"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/aichat"
	"gotero/internal/aiicons"
	"gotero/internal/langtr"
)

const trTestText = "Hola, ¿cómo estás?"

func trServiceByName(name string) trService {
	for _, svc := range trServices {
		if svc.Name == name || tr(svc.Name) == name {
			return svc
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
	st := &a.langtr
	if st.loaded {
		return
	}
	st.loaded = true
	st.inputs = map[string]*ui.Signal[string]{}
	for _, svc := range trServices {
		for _, f := range svc.Fields {
			key := trPrefKey(svc.Kind, f.Key)
			st.inputs[key] = ui.NewSignal(a.st.Pref(key, ""))
		}
	}
}

func (a *App) trSaveInputs(kind string) {
	for _, f := range trServiceByKind(kind).Fields {
		if v := a.langtr.inputs[trPrefKey(kind, f.Key)]; v != nil {
			if err := a.st.SetPref(trPrefKey(kind, f.Key), strings.TrimSpace(v.Peek())); err != nil {
				a.setStatus(tr("密钥没存上"))
			}
		}
	}
	a.trReset()
}

func (a *App) trTestService(kind string) {
	st := &a.langtr
	if st.busy {
		return
	}
	rev := a.trSig().testRev
	st.busy = true
	st.msgFor = kind
	st.msg = tr("正在连接…")
	st.msgKind = 0
	bumpRev(rev)
	a.trSaveInputs(kind)
	done := func(msg string, msgKind int) {
		a.onUI(func() {
			st.busy = false
			st.msg = msg
			st.msgKind = msgKind
			bumpRev(rev)
		})
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		svc, _, err := a.trNewService(kind, a.langtr.client)
		if err == nil {
			var res langtr.Result
			res, err = langtr.NewEngine(svc).Translate(ctx, langtr.Request{Text: trTestText, From: "auto", To: a.trTarget()})
			if err == nil {
				done(tr("连上了，译文：")+res.Text, trMsgOK)
				return
			}
		}
		done(err.Error(), trMsgBad)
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
		a.prefsChanged()
	})
}

type trTestState struct {
	busy bool
	msg  string
	kind int
}

func (a *App) trTestRow(kind, svcName string, disabled bool) {
	rev := a.trSig().testRev
	state := func() trTestState {
		rev.Get()
		st := &a.langtr
		if st.msgFor != kind {
			return trTestState{}
		}
		return trTestState{busy: st.busy, msg: st.msg, kind: st.msgKind}
	}
	ui.Row().Style(s.Align(s.Center), s.Gap(spaceGroup), s.Padding(spaceGroup, spaceInset), s.MinHeight(40)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.DynamicOn(state, func(v trTestState) {
				line := func(text string, color s.Color) {
					ui.Text(text).Style(s.FontSize(settingsRowDesc), s.TextColor(color), s.LineHeight(1.4), s.Grow(1), s.Shrink(1))
				}
				switch {
				case v.busy:
					line(tr("正在连接…"), s.Palette.TextMuted)
				case v.msg == "":
					line(tr("发一句话过去，看能不能连上"), s.Palette.TextMuted)
				case v.kind == trMsgOK:
					ui.Row().Style(s.Align(s.Center), s.Gap(spaceGroup), s.Grow(1)).Children(func() {
						ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.Background(s.Palette.Success), s.NoShrink(true))
						line(v.msg, s.Palette.Success)
					})
				case v.kind == trMsgBad:
					line(v.msg, s.Palette.Danger)
				default:
					line(v.msg, s.Palette.TextMuted)
				}
			})
		})
		ui.Button(tr("试一下")).
			Label(trf("测试%s", svcName)).
			Disabled(func() bool {
				rev.Get()
				return a.langtr.busy || disabled
			}).
			OnClick(func() { a.trTestService(kind) })
	})
}

func (a *App) trModelChip() {
	p, model, ok := a.trAIResolve()
	if !ok {
		return
	}
	var labels []string
	sels := map[string]string{}
	current := ""
	for _, pv := range a.aiProviders() {
		if !pv.Usable() {
			continue
		}
		for _, m := range pv.Models {
			label := pv.Name + " · " + m
			labels = append(labels, label)
			sels[label] = aichat.Selection(pv.ID, m)
			if pv.ID == p.ID && m == model {
				current = label
			}
		}
	}
	choice := ui.NewSignal(current)
	aiicons.Show(aiicons.For(p.ID, p.BaseURL, model), 14)
	marginSelect(choice, labels).Label(tr("换模型")).OnChange(func() {
		sel := sels[choice.Peek()]
		if sel == "" || a.st == nil {
			return
		}
		_ = a.st.SetPref(prefTrAIModel, sel)
		a.trReset()
		a.prefsChanged()
	}).Style(s.MaxWidth(240))
}

func (a *App) settingsTranslate() {
	if !a.translateOn() {
		return
	}
	a.trSettingsLoad()
	curSvc := trServiceByKind(a.st.Pref(prefTrSvc, trDefaultSvc))
	svcDesc := ""
	if len(curSvc.Fields) == 0 {
		svcDesc = tr(curSvc.Note)
	}

	_, _, hasAI := a.trAIResolve()
	a.settingsCap(tr("用哪家翻"), func() {
		ui.Text(tr("选中的文字只发给这一家")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		if curSvc.Kind == "ai" && hasAI {
			ui.Button(tr("从其他工具导入…")).OnClick(a.trOpenImport)
		}
	})

	a.settingsCard(func() {
		a.settingsRow(tr("翻译服务"), svcDesc, func() {
			labels := make([]string, len(trServices))
			for i, svc := range trServices {
				labels[i] = tr(svc.Name)
			}
			choice := ui.NewSignal(tr(curSvc.Name))
			marginSelect(choice, labels).Label(tr("翻译服务")).OnChange(func() {
				a.st.SetPref(prefTrSvc, trServiceByName(choice.Peek()).Kind)
				a.langtr.mu.Lock()
				a.langtr.kind = ""
				a.langtr.mu.Unlock()
				a.trReset()
				a.prefsChanged()
			})
		})

		if curSvc.Kind == "ai" {
			a.settingsRowSep()
			desc := tr("用「AI 问答」里配好的模型服务，不用再填一遍密钥")
			if !hasAI {
				desc = tr("共用「AI 问答」里的模型服务")
			}
			a.settingsRow(tr("模型"), desc, func() {
				if hasAI {
					a.trModelChip()
					return
				}
				ui.Button(tr("从 magpie / CC Switch 导入…")).OnClick(a.trOpenImport)
				ui.Button(tr("去配置模型")).OnClick(a.openAISettings)
			})
		}

		if len(curSvc.Fields) > 0 {
			a.settingsRowSep()
			svcName := tr(curSvc.Name)
			ui.Column().Style(s.Width(s.Fill), s.Gap(spaceInset), s.Padding(spacePair, spaceInset)).Children(func() {
				for i, f := range curSvc.Fields {
					value := a.langtr.inputs[trPrefKey(curSvc.Kind, f.Key)]
					if value == nil {
						continue
					}
					fLabel := tr(f.Label)
					fieldTitle := fLabel
					if len(curSvc.Fields) == 1 {
						fieldTitle = svcName + " " + fLabel
					}
					ui.Column().Style(s.Width(s.Fill), s.Gap(spaceGroup)).Children(func() {
						ui.Text(fieldTitle).Style(s.FontSize(settingsRowLabel), s.FontWeight(500))
						hint := f.Hint
						if hint == "" {
							hint = fLabel
						}
						in := ui.TextInput(value).Placeholder(hint)
						if f.Password {
							in.Password(true)
						}
						in.Label(svcName + " " + fLabel).
							OnChange(func() { a.trSaveInputs(curSvc.Kind) }).
							Style(s.Width(s.Fill))
						if i == len(curSvc.Fields)-1 {
							note := tr("只存在这台电脑上。")
							if svcNote := tr(curSvc.Note); svcNote != "" {
								note = trf("%s。%s", svcNote, note)
							}
							ui.Text(note).Style(s.FontSize(settingsRowDesc), s.TextColor(s.Palette.TextMuted), s.LineHeight(1.4))
						}
					})
				}
			})

			a.settingsRowSep()
			a.trTestRow(curSvc.Kind, svcName, false)
		}

		a.settingsRowSep()
		a.settingsRow(tr("翻成"), tr("原文语言自动识别"), func() {
			targets := langtr.Targets()
			labels := make([]string, len(targets))
			for i, tg := range targets {
				labels[i] = tr(tg.Name)
			}
			choice := ui.NewSignal(tr(langtr.TargetName(a.trTarget())))
			marginSelect(choice, labels).Label(tr("翻成")).OnChange(func() {
				a.st.SetPref(prefTrTo, trTargetFromName(choice.Peek()))
				a.trReset()
			})
		})

		a.settingsRowSep()
		auto := ui.NewSignal(a.trAuto())
		a.settingsSwitchRow(tr("选中文字后自动翻译"), "", auto, func(on bool) {
			a.setBoolPref(prefTrAuto, on)
		})

		a.settingsRowSep()
		a.settingsRow(tr("译文字号"), tr("默认按打开文献的缩放比例自动适配"), func() {
			c := ui.Current()
			curScale := strings.TrimSpace(strings.ToLower(a.st.Pref(prefTrFontScale, "auto")))
			idx := 1
			for i, k := range trFontScaleKeys {
				if k == curScale {
					idx = i
				}
			}
			labels := make([]string, len(trFontScaleLabels))
			for i, l := range trFontScaleLabels {
				labels[i] = tr(l)
			}
			sel := ui.NewSignal(idx)
			ui.Segmented(sel, labels...).Label(tr("译文字号")).OnChange(func() {
				i := sel.Peek()
				if i >= 0 && i < len(trFontScaleKeys) {
					_ = a.st.SetPref(prefTrFontScale, trFontScaleKeys[i])
					a.prefsChanged()
				}
			}).Style(s.FontSize(settingsRowLabel), s.Background(func() s.Color { return marginColor(c.Theme()) }))
		})
	})
	a.aiImportDialog()
}
