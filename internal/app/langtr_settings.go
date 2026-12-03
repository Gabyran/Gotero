package app

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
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

	a.settingsSection(c, tr("翻译"))
	a.settingsHint(c, tr("划词翻译和条目的标题、摘要译文都用这里选的服务。选中的文字只发给这一家。"))

	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		a.settingsLabel(c, tr("服务"))
		labels := make([]string, len(trServices))
		for i, svc := range trServices {
			labels[i] = tr(svc.Name)
		}
		if ui.Select(c, &s.svcChoice, labels).Width(190).Label(tr("翻译服务")).Changed() {
			a.st.SetPref(prefTrSvc, trServiceByName(s.svcChoice).Kind)
			a.langtr.mu.Lock()
			a.langtr.kind = ""
			a.langtr.mu.Unlock()
			a.trReset()
		}
		ui.Text(c, tr(trServiceByName(s.svcChoice).Note)).FontSize(11).TextColor(t.TextMuted).Grow(1)
		if ui.Button(c, tr("测试当前服务")).Disabled(s.busy).Clicked() {
			a.trTestService(trServiceByName(s.svcChoice).Kind)
		}
	})

	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		a.settingsLabel(c, tr("目标语言"))
		targets := langtr.Targets()
		labels := make([]string, len(targets))
		for i, tg := range targets {
			labels[i] = tr(tg.Name)
		}
		if ui.Select(c, &s.toChoice, labels).Width(160).Label(tr("目标语言")).Changed() {
			a.st.SetPref(prefTrTo, trTargetFromName(s.toChoice))
			a.trReset()
		}
		a.settingsHint(c, tr("原文语言自动识别"))
	})

	auto := s.auto
	if ui.Checkbox(c, &auto, tr("选中文字后自动翻译")).FontSize(settingsTextSize).Changed() {
		s.auto = auto
		a.setBoolPref(prefTrAuto, auto)
	}

	a.settingsSection(c, tr("密钥"))
	a.settingsHint(c, tr("密钥只存在这台电脑上，不会写进日志，也不会出现在报错里。"))
	svcNameW := float32(96)
	if i18n.Current() == i18n.EnUS {
		svcNameW = 132
	}
	any := false
	for _, svc := range trServices {
		if len(svc.Fields) == 0 {
			continue
		}
		any = true
		svcName := tr(svc.Name)
		ui.Column(c).Gap(4).Padding(6, 8).Radius(6).Background(t.Surface).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, svcName).FontSize(12).Bold().Width(svcNameW)
				for _, f := range svc.Fields {
					p := s.inputs[trPrefKey(svc.Kind, f.Key)]
					if p == nil {
						continue
					}
					fLabel := tr(f.Label)
					in := ui.TextInput(c, p).Grow(1).Placeholder(fLabel).Label(svcName + " " + fLabel)
					if f.Password {
						in.Password()
					}
					if f.Hint != "" && strings.TrimSpace(*p) == "" {
						in.Placeholder(f.Hint)
					}
				}
				tb := ui.ButtonBase(c).Padding(4, 10).Radius(5).Label(trf("测试%s", svcName)).Disabled(s.busy)
				if tb.Hovered() {
					tb.Background(t.SurfaceHover)
				}
				tb.Children(func() {
					ui.Text(c, tr("测试一下")).FontSize(12)
				})
				if tb.Clicked() {
					a.trTestService(svc.Kind)
				}
			})
			ui.Text(c, tr(svc.Note)).FontSize(11).TextColor(t.TextMuted)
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
		a.settingsHint(c, tr("当前服务不需要密钥。"))
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		if ui.Button(c, tr("保存密钥")).Clicked() {
			for _, svc := range trServices {
				a.trSaveInputs(svc.Kind)
			}
			a.setStatus(tr("翻译密钥存好了"))
		}
		if s.busy {
			ui.Text(c, tr("正在连接…")).FontSize(11).TextColor(t.TextMuted)
		}
	})
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, trf("当前服务：%s → %s", tr(trServiceByKind(a.trKind()).Name), tr(langtr.TargetName(a.trTarget())))).
			FontSize(11).TextColor(t.TextMuted)
	})
}
