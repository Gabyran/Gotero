package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/langtr"
)

const trTestText = "Hola, ¿cómo estás?"

func trServiceByName(name string) trService {
	for _, s := range trServices {
		if s.Name == name {
			return s
		}
	}
	return trServices[0]
}

func trTargetFromName(name string) string {
	for _, t := range langtr.Targets() {
		if t.Name == name {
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
	s.svcChoice = trServiceByKind(a.st.Pref(prefTrSvc, trDefaultSvc)).Name
	s.toChoice = langtr.TargetName(a.trTarget())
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
				a.setStatus("密钥没存上")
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
	s.msg = "正在连接…"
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
					s.msg = "连上了，译文：" + res.Text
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

	a.settingsSection(c, "翻译")
	a.settingsHint(c, "划词翻译和条目的标题、摘要译文都用这里选的服务。选中的文字只发给这一家。")

	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		a.settingsLabel(c, "服务")
		labels := make([]string, len(trServices))
		for i, svc := range trServices {
			labels[i] = svc.Name
		}
		if ui.Select(c, &s.svcChoice, labels).Width(190).Label("翻译服务").Changed() {
			a.st.SetPref(prefTrSvc, trServiceByName(s.svcChoice).Kind)
			a.langtr.mu.Lock()
			a.langtr.kind = ""
			a.langtr.mu.Unlock()
			a.trReset()
		}
		ui.Text(c, trServiceByName(s.svcChoice).Note).FontSize(11).TextColor(t.TextMuted).Grow(1)
		if ui.Button(c, "测试当前服务").Disabled(s.busy).Clicked() {
			a.trTestService(trServiceByName(s.svcChoice).Kind)
		}
	})

	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		a.settingsLabel(c, "目标语言")
		targets := langtr.Targets()
		labels := make([]string, len(targets))
		for i, tg := range targets {
			labels[i] = tg.Name
		}
		if ui.Select(c, &s.toChoice, labels).Width(160).Label("目标语言").Changed() {
			a.st.SetPref(prefTrTo, trTargetFromName(s.toChoice))
			a.trReset()
		}
		a.settingsHint(c, "原文语言自动识别")
	})

	auto := s.auto
	if ui.Checkbox(c, &auto, "选中文字后自动翻译").FontSize(settingsTextSize).Changed() {
		s.auto = auto
		a.setBoolPref(prefTrAuto, auto)
	}

	a.settingsSection(c, "密钥")
	a.settingsHint(c, "密钥只存在这台电脑上，不会写进日志，也不会出现在报错里。")
	any := false
	for _, svc := range trServices {
		if len(svc.Fields) == 0 {
			continue
		}
		any = true
		ui.Column(c).Gap(4).Padding(6, 8).Radius(6).Background(t.Surface).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, svc.Name).FontSize(12).Bold().Width(96)
				for _, f := range svc.Fields {
					p := s.inputs[trPrefKey(svc.Kind, f.Key)]
					if p == nil {
						continue
					}
					in := ui.TextInput(c, p).Grow(1).Placeholder(f.Label).Label(svc.Name + " " + f.Label)
					if f.Password {
						in.Password()
					}
					if f.Hint != "" && strings.TrimSpace(*p) == "" {
						in.Placeholder(f.Hint)
					}
				}
				tb := ui.ButtonBase(c).Padding(4, 10).Radius(5).Label("测试" + svc.Name).Disabled(s.busy)
				if tb.Hovered() {
					tb.Background(t.SurfaceHover)
				}
				tb.Children(func() {
					ui.Text(c, "测试一下").FontSize(12)
				})
				if tb.Clicked() {
					a.trTestService(svc.Kind)
				}
			})
			ui.Text(c, svc.Note).FontSize(11).TextColor(t.TextMuted)
			if s.msgFor == svc.Kind && s.msg != "" {
				color := t.TextMuted
				switch s.msgKind {
				case trMsgOK:
					color = t.Success
				case trMsgBad:
					color = t.Danger
				}
				ui.Text(c, s.msg).FontSize(11).TextColor(color).LineHeight(1.4)
			}
		})
	}
	if !any {
		a.settingsHint(c, "当前服务不需要密钥。")
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		if ui.Button(c, "保存密钥").Clicked() {
			for _, svc := range trServices {
				a.trSaveInputs(svc.Kind)
			}
			a.setStatus("翻译密钥存好了")
		}
		if s.busy {
			ui.Text(c, "正在连接…").FontSize(11).TextColor(t.TextMuted)
		}
	})
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, fmt.Sprintf("当前服务：%s → %s", trServiceByKind(a.trKind()).Name, langtr.TargetName(a.trTarget()))).
			FontSize(11).TextColor(t.TextMuted)
	})
}
