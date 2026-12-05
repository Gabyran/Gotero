package app

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/aichat"
	"gotero/internal/aiicons"
	"gotero/internal/icons"
	"gotero/internal/importer"
)

type aiSvcTest struct {
	busy bool
	ok   bool
	msg  string
}

type aiSvcForm struct {
	id, name, base, models, key string
	proto                       int
	hasKey                      bool
	autoName                    string
	icon                        string
	iconBusy                    bool
	iconMsg                     string
}

type aiSettingsState struct {
	open   string
	form   aiSvcForm
	adding bool
	tests  map[string]*aiSvcTest
	model  string

	imp aiImportState
}

type aiImportState struct {
	open      bool
	loading   bool
	srcs      []importer.ExternalAISource
	picked    map[string]bool
	msg       string
	onDone    func(n int)
	detectSeq int
}

var aiProtoLabels = []string{"对话接口", "Responses 接口", "Claude 格式"}
var aiProtos = []aichat.Protocol{aichat.ProtocolChat, aichat.ProtocolResponses, aichat.ProtocolAnthropic}

func aiProtoIndex(p aichat.Protocol) int {
	for i, x := range aiProtos {
		if x == p {
			return i
		}
	}
	return 0
}

func aiProtoName(p aichat.Protocol) string { return tr(aiProtoLabels[aiProtoIndex(p)]) }

func (a *App) openAISettings() {
	a.set.pane = paneAI
	a.openSettingsFn()
	a.invalidate()
}

func (a *App) aiProviders() []aichat.Provider {
	if a.st == nil {
		return nil
	}
	return aichat.ParseProviders(a.st.Pref(aichat.PrefProviders, ""))
}

func (a *App) aiSaveProviders(ps []aichat.Provider) {
	if a.st == nil {
		return
	}
	a.st.SetPref(aichat.PrefProviders, aichat.EncodeProviders(ps))
	used := make([]string, 0, len(ps))
	for _, p := range ps {
		used = append(used, p.Icon)
	}
	aiicons.Prune(used)
	if _, _, ok := aichat.Resolve(ps, a.st.Pref(aichat.PrefDefault, "")); !ok {
		a.st.SetPref(aichat.PrefDefault, "")
	}
}

func aiSvcHost(base string) string {
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil || u.Host == "" {
		return strings.TrimSpace(base)
	}
	return u.Host
}

func aiSvcTitle(p aichat.Provider) string {
	if n := strings.TrimSpace(p.Name); n != "" {
		return n
	}
	if n := aiNameFromBase(p.BaseURL); n != "" {
		return n
	}
	return aiSvcHost(p.BaseURL)
}

var aiSecondLevel = map[string]bool{"com": true, "net": true, "org": true, "co": true, "ac": true, "edu": true, "gov": true}

func aiNameFromBase(base string) string {
	b := strings.TrimSpace(base)
	if b != "" && !strings.Contains(b, "://") {
		b = "https://" + b
	}
	u, err := url.Parse(b)
	if err != nil || u.Hostname() == "" {
		return ""
	}
	h := strings.ToLower(u.Hostname())
	if aiIsLocal(b) || net.ParseIP(h) != nil {
		return u.Host
	}
	parts := strings.Split(h, ".")
	if len(parts) < 2 {
		return h
	}
	i := len(parts) - 2
	if i > 0 && aiSecondLevel[parts[i]] && len(parts[len(parts)-1]) == 2 {
		i--
	}
	n := parts[i]
	if n == "" {
		return h
	}
	return strings.ToUpper(n[:1]) + n[1:]
}

func (f *aiSvcForm) syncName() {
	auto := aiNameFromBase(f.base)
	if strings.TrimSpace(f.name) == "" || f.name == f.autoName {
		f.name = auto
	}
	f.autoName = auto
}

func aiIsLocal(base string) bool {
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil {
		return false
	}
	h := u.Hostname()
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

func aiProviderIcon(c *ui.Context, p aichat.Provider, size float32) {
	if !aiicons.Show(c, aiGroupIcon(p), size) {
		ui.Box(c).Size(size, size).Shrink(0)
	}
}

func (a *App) settingsAI(c *ui.Context) {
	t := c.Theme()
	s := &a.aiSet
	if s.tests == nil {
		s.tests = map[string]*aiSvcTest{}
	}
	ps := a.aiProviders()
	a.settingsHead(c, tr("AI 问答"), tr("在阅读器右侧问当前这篇文献。用你自己的模型服务。"))

	aiOn := a.aiOn()
	a.settingsCard(c, func() {
		if a.settingsSwitchRow(c, "ai.on", tr("启用阅读器 AI 问答"), tr("关闭后隐藏阅读器顶栏「问答」、右侧问答栏和选区「问问」入口"), &aiOn) {
			a.setAIOn(aiOn)
		}
	})
	if !aiOn {
		return
	}

	if len(ps) > 0 {
		a.settingsCap(c, tr("默认模型"), nil)
		a.settingsCard(c, func() {
			a.settingsRow(c, tr("新对话用哪个模型"), tr("在问答栏里随时可以换"), func() {
				a.aiDefaultSelect(c, ps)
			})
		})
	}

	a.settingsCap(c, tr("模型服务"), func() {
		if len(ps) > 0 {
			ui.Text(c, fmt.Sprintf(tr("%d 个"), len(ps))).FontSize(12).TextColor(t.TextMuted).FontFeatures("tnum")
		}
		if ui.Button(c.Key("ai.import"), tr("从其他工具导入…")).Clicked() {
			a.aiOpenImport(nil)
		}
	})
	a.settingsCard(c, func() {
		def, _, _ := aichat.Resolve(ps, a.st.Pref(aichat.PrefDefault, ""))
		for i, p := range ps {
			if i > 0 {
				a.settingsRowSep(c)
			}
			a.aiSvcRow(c, p, p.ID == def.ID)
			if s.open == p.ID && !s.adding {
				a.aiSvcEditor(c, false)
			}
		}
		if len(ps) > 0 {
			a.settingsRowSep(c)
		}
		if s.adding {
			a.aiSvcEditor(c, true)
		} else {
			ui.Row(c).FillWidth().Padding(6, 8).Children(func() {
				b := ui.ButtonBase(c.Key("ai.add")).Height(28).Padding(0, 8).Radius(6).Gap(5).AlignItems(ui.Center).Label(tr("添加服务"))
				hovered := b.Hovered()
				if hovered {
					b.Background(t.SurfaceHover)
				}
				hoverFade(b, hovered)
				b.Children(func() {
					ui.Icon(c, icons.Get("plus")).FontSize(14).TextColor(t.TextMuted)
					ui.Text(c, tr("添加服务")).FontSize(12.5)
				})
				if b.Clicked() {
					s.adding = true
					s.open = ""
					s.form = aiSvcForm{}
				}
			})
		}
	})
	ui.Text(c, tr("从 LLM for Zotero 和 Awesome GPT 搬来的配置都在这里。密钥不会显示出来。")).FontSize(12).LineHeight(1.42).TextColor(t.TextMuted).Padding(10, 2)
	a.aiImportDialog(c)
}

func (a *App) aiDefaultSelect(c *ui.Context, ps []aichat.Provider) {
	var labels []string
	var sels []string
	cur := ""
	p0, m0, _ := aichat.Resolve(ps, a.st.Pref(aichat.PrefDefault, ""))
	for _, p := range ps {
		if !p.Usable() {
			continue
		}
		for _, m := range p.Models {
			l := m + " · " + aiSvcTitle(p)
			labels = append(labels, l)
			sels = append(sels, aichat.Selection(p.ID, m))
			if p.ID == p0.ID && m == m0 {
				cur = l
			}
		}
	}
	if len(labels) == 0 {
		ui.Text(c, tr("还没有能用的服务")).FontSize(12).TextColor(c.Theme().TextMuted)
		return
	}
	a.aiSet.model = cur
	if marginSelect(c.Key("ai.default"), &a.aiSet.model, labels).Label(tr("新对话用哪个模型")).MinWidth(236).Changed() {
		for i, l := range labels {
			if l == a.aiSet.model {
				a.st.SetPref(aichat.PrefDefault, sels[i])
			}
		}
	}
}

func (a *App) aiSvcStatus(c *ui.Context, p aichat.Provider) {
	t := c.Theme()
	dot, text := t.TextMuted.Alpha(0.5), tr("未测试")
	if tst := a.aiSet.tests[p.ID]; tst != nil && !tst.busy {
		if tst.ok {
			dot, text = t.Success, tr("可用")
		} else {
			dot, text = t.Danger, tr("连不上")
		}
	} else if strings.TrimSpace(p.Key) == "" && !aiIsLocal(p.BaseURL) {
		dot, text = t.Warning, tr("缺密钥")
	} else if !p.Usable() {
		dot, text = t.Warning, tr("缺模型名")
	}
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Size(7, 7).Radius(4).Background(dot)
		ui.Text(c, text).FontSize(12).TextColor(t.TextMuted)
	})
}

func (a *App) aiSvcRow(c *ui.Context, p aichat.Provider, isDefault bool) {
	t := c.Theme()
	s := &a.aiSet
	open := s.open == p.ID && !s.adding
	row := ui.ButtonBase(c.Key("ai.svc."+p.ID)).FillWidth().Padding(9, 14).MinHeight(48).Gap(10).AlignItems(ui.Center).Label(aiSvcTitle(p))
	if row.Hovered() && !open {
		row.Background(t.SurfaceHover)
	}
	row.Children(func() {
		aiProviderIcon(c, p, 18)
		ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, aiSvcTitle(p)).FontSize(settingsRowLabel).SingleLine().Shrink(1)
				if isDefault {
					ui.Text(c, tr("默认")).FontSize(10.5).TextColor(t.Accent).Background(t.Accent.Alpha(0.1)).Padding(0, 5).Radius(4)
				}
			})
			ui.Text(c, aiSvcHost(p.BaseURL)+" · "+aiProtoName(p.Protocol)+" · "+fmt.Sprintf(tr("%d 个模型"), len(p.Models))).FontSize(settingsRowDesc).TextColor(t.TextMuted).SingleLine()
		})
		a.aiSvcStatus(c, p)
		chev := "chevron-right"
		if open {
			chev = "chevron-down"
		}
		ui.Icon(c, icons.Get(chev)).FontSize(16).TextColor(t.TextMuted)
	})
	if row.Clicked() {
		if open {
			s.open = ""
			return
		}
		s.adding = false
		s.open = p.ID
		s.form = aiSvcForm{id: p.ID, name: aiSvcTitle(p), base: p.BaseURL, models: strings.Join(p.Models, ", "), proto: aiProtoIndex(p.Protocol), hasKey: strings.TrimSpace(p.Key) != "", autoName: aiNameFromBase(p.BaseURL), icon: p.Icon}
	}
}

func aiFormField(c *ui.Context, label string, body func(), hint string) {
	t := c.Theme()
	ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Start).Children(func() {
		ui.Text(c, label).FontSize(12.5).TextColor(t.TextMuted).Width(64).Margin(6, 0, 0, 0).Shrink(0)
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(4).Children(func() {
			body()
			if hint != "" {
				ui.Text(c, hint).FontSize(11.5).LineHeight(1.4).TextColor(t.TextMuted)
			}
		})
	})
}

func (f aiSvcForm) provider(old aichat.Provider) aichat.Provider {
	p := old
	p.Name = strings.TrimSpace(f.name)
	if p.Name == "" {
		p.Name = aiNameFromBase(f.base)
	}
	p.BaseURL = strings.TrimRight(strings.TrimSpace(f.base), "/")
	p.Protocol = aiProtos[f.proto]
	p.Models = nil
	for _, m := range strings.FieldsFunc(f.models, func(r rune) bool { return r == ',' || r == '，' || r == '\n' || r == ' ' }) {
		if m = strings.TrimSpace(m); m != "" {
			p.Models = append(p.Models, m)
		}
	}
	if k := strings.TrimSpace(f.key); k != "" {
		p.Key = k
	}
	p.Icon = f.icon
	return p
}

func aiNewProviderID(ps []aichat.Provider, base string) string {
	id := strings.NewReplacer(".", "-", ":", "-").Replace(aiSvcHost(base))
	if id == "" {
		id = "svc"
	}
	taken := map[string]bool{}
	for _, p := range ps {
		taken[p.ID] = true
	}
	out := id
	for i := 2; taken[out]; i++ {
		out = fmt.Sprintf("%s-%d", id, i)
	}
	return out
}

func (a *App) aiSvcEditor(c *ui.Context, adding bool) {
	t := c.Theme()
	s := &a.aiSet
	f := &s.form
	k := "ai.edit."
	if adding {
		k = "ai.new."
	}
	ui.Column(c).FillWidth().Gap(10).Padding(4, 14, 14, 42).Children(func() {
		if adding {
			ui.Text(c, tr("添加服务")).FontSize(13).FontWeight(500).Margin(6, 0, 0, 0)
		}
		aiFormField(c, tr("名字"), func() {
			ui.TextInput(c.Key(k+"name"), &f.name).FillWidth().Placeholder(aiNameFromBase(f.base)).Label(tr("名字"))
		}, tr("按接口地址自动填的，可以改"))
		aiFormField(c, tr("接口地址"), func() {
			in := ui.TextInput(c.Key(k+"base"), &f.base).FillWidth().Placeholder("https://api.example.com/v1").Label(tr("接口地址"))
			if adding {
				in.AutoFocus()
			}
			if in.Changed() {
				f.syncName()
			}
		}, map[bool]string{true: tr("一般以 /v1 结尾，服务商的文档里有"), false: ""}[adding])
		a.aiIconField(c, k, f, adding)
		aiFormField(c, tr("协议"), func() {
			ui.Segmented(c.Key(k+"proto"), &f.proto, tr(aiProtoLabels[0]), tr(aiProtoLabels[1]), tr(aiProtoLabels[2])).Label(tr("协议"))
		}, map[bool]string{true: tr("不确定就选「对话接口」，大多数服务都支持"), false: ""}[adding])
		aiFormField(c, tr("模型"), func() {
			ui.TextInput(c.Key(k+"models"), &f.models).FillWidth().Placeholder(tr("比如 gpt-5.4")).Label(tr("模型"))
		}, tr("几个都行，用逗号隔开"))
		aiFormField(c, tr("密钥"), func() {
			if f.hasKey && !adding {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, tr("已设置")).FontSize(12.5)
					if ui.Button(c.Key(k+"rekey"), tr("换一个…")).Clicked() {
						f.hasKey = false
					}
				})
				return
			}
			ui.TextInput(c.Key(k+"key"), &f.key).FillWidth().Password().Placeholder(tr("粘贴密钥")).Label(tr("密钥"))
		}, "")
		var tst *aiSvcTest
		if !adding {
			tst = s.tests[f.id]
		} else {
			tst = s.tests[""]
		}
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Padding(4, 0, 0, 76).Children(func() {
			if adding {
				if ui.PrimaryButton(c.Key(k+"save"), tr("测试并保存")).Disabled(strings.TrimSpace(f.base) == "" || strings.TrimSpace(f.models) == "" || (tst != nil && tst.busy)).Clicked() {
					a.aiTestForm(true)
				}
				if ui.Button(c.Key(k+"cancel"), tr("取消")).Clicked() {
					s.adding = false
					delete(s.tests, "")
				}
			} else {
				if ui.Button(c.Key(k+"test"), tr("测试连接")).Disabled(tst != nil && tst.busy).Clicked() {
					a.aiSaveForm()
					a.aiTestForm(false)
				}
			}
			if tst != nil {
				col := t.TextMuted
				msg := tst.msg
				switch {
				case tst.busy:
					msg = tr("正在连接…")
				case tst.ok:
					col = t.Success
				default:
					col = t.Danger
				}
				ui.Text(c, msg).FontSize(12).TextColor(col).Shrink(1).MaxLines(2)
			}
			ui.Spacer(c)
			if !adding {
				del := ui.ButtonBase(c.Key(k+"del")).Height(28).Padding(0, 10).Radius(6).Label(tr("删除"))
				hovered := del.Hovered()
				if hovered {
					del.Background(t.Danger.Alpha(0.08))
				}
				hoverFade(del, hovered)
				del.Children(func() { ui.Text(c, tr("删除")).FontSize(12.5).TextColor(t.Danger) })
				if del.Clicked() {
					a.aiDeleteProvider(f.id)
				}
			}
		})
	})
	if !adding && (f.name != "" || f.base != "") {
		a.aiSaveFormIfChanged()
	}
}

func (a *App) aiSaveFormIfChanged() {
	ps := a.aiProviders()
	for i, p := range ps {
		if p.ID != a.aiSet.form.id {
			continue
		}
		np := a.aiSet.form.provider(p)
		if np.Name == p.Name && np.BaseURL == p.BaseURL && np.Protocol == p.Protocol && strings.Join(np.Models, ",") == strings.Join(p.Models, ",") && np.Key == p.Key && np.Icon == p.Icon {
			return
		}
		if np.BaseURL == "" || len(np.Models) == 0 {
			return
		}
		ps[i] = np
		a.aiSaveProviders(ps)
		if np.Key != p.Key {
			a.aiSet.form.key = ""
			a.aiSet.form.hasKey = true
		}
		delete(a.aiSet.tests, np.ID)
		return
	}
}

func (a *App) aiSaveForm() { a.aiSaveFormIfChanged() }

func (a *App) aiDeleteProvider(id string) {
	ps := a.aiProviders()
	out := ps[:0]
	for _, p := range ps {
		if p.ID != id {
			out = append(out, p)
		}
	}
	a.aiSaveProviders(out)
	a.aiSet.open = ""
	delete(a.aiSet.tests, id)
}

var aiTestClient = &http.Client{Timeout: 30 * time.Second}

func (a *App) aiTestForm(adding bool) {
	s := &a.aiSet
	var p aichat.Provider
	key := ""
	if adding {
		p = s.form.provider(aichat.Provider{})
	} else {
		for _, x := range a.aiProviders() {
			if x.ID == s.form.id {
				p = x
				key = x.ID
			}
		}
	}
	if !p.Usable() {
		s.tests[key] = &aiSvcTest{msg: tr("接口地址和模型都要填")}
		return
	}
	tst := &aiSvcTest{busy: true}
	s.tests[key] = tst
	model := p.Models[0]
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		start := time.Now()
		_, err := aichat.Stream(ctx, aiTestClient, p, model, []aichat.Message{{Role: "user", Content: "回一个字：好"}}, func(string) {})
		took := time.Since(start)
		a.onUI(func() {
			tst.busy = false
			if err != nil {
				tst.msg = aiErrLine(err, aiSvcHost(p.BaseURL))
			} else {
				tst.ok = true
				tst.msg = fmt.Sprintf(tr("能用，%.1f 秒回了一句"), took.Seconds())
			}
			if adding && err == nil {
				ps := a.aiProviders()
				p.ID = aiNewProviderID(ps, p.BaseURL)
				ps = append(ps, p)
				a.aiSaveProviders(ps)
				if strings.TrimSpace(a.st.Pref(aichat.PrefDefault, "")) == "" {
					a.st.SetPref(aichat.PrefDefault, aichat.Selection(p.ID, model))
				}
				s.adding = false
				s.tests[p.ID] = tst
				delete(s.tests, "")
			}
			a.invalidate()
		})
	}()
}

func aiErrLine(err error, host string) string {
	if e, ok := err.(*aichat.Error); ok {
		return aiErrTitle(e) + tr("：") + aiHint(e, host)
	}
	return err.Error()
}

func (a *App) aiOpenImport(onDone func(int)) {
	im := &a.aiSet.imp
	im.open = true
	im.loading = true
	im.msg = ""
	im.picked = map[string]bool{}
	im.onDone = onDone
	im.detectSeq++
	seq := im.detectSeq
	go func() {
		srcs := detectExternalAI()
		a.onUI(func() {
			if im.detectSeq != seq {
				return
			}
			im.srcs = srcs
			im.loading = false
			a.invalidate()
		})
	}()
}

func aiPickKey(src, id string) string { return src + "\x00" + id }

func (im *aiImportState) count() int {
	n := 0
	for _, on := range im.picked {
		if on {
			n++
		}
	}
	return n
}

func (im *aiImportState) chosen() []importer.ExternalAISource {
	var out []importer.ExternalAISource
	for _, src := range im.srcs {
		x := src
		x.Providers = nil
		for _, p := range src.Providers {
			if im.picked[aiPickKey(src.ID, p.ID)] {
				x.Providers = append(x.Providers, p)
			}
		}
		if len(x.Providers) > 0 {
			out = append(out, x)
		}
	}
	return out
}

func (a *App) aiImportDialog(c *ui.Context) {
	im := &a.aiSet.imp
	if !im.open {
		return
	}
	t := c.Theme()
	marginDialog(c, &im.open, 0.28, func(_, panel ui.Element) {
		panel.Width(520).MaxHeight(600).Padding(20).Radius(12).Background(t.Background).Border(1, t.Border).Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, 0.18)).Label(tr("从其他工具导入"))
		panel.Children(func() {
			ui.Column(c).FillWidth().Gap(14).Grow(1).MinHeight(0).Children(func() {
				ui.Column(c).Gap(4).Children(func() {
					ui.Text(c, tr("从其他工具导入")).Font(settingsTitleFont).FontSize(17).FontWeight(600)
					ui.Text(c, tr("这台电脑上找到这些模型服务。勾了哪条才加哪条，已有的服务和默认模型不会动。")).FontSize(12.5).LineHeight(1.45).TextColor(t.TextMuted)
				})
				ui.Scroll(c.Key("ai.imp.scroll")).FillWidth().Grow(1).Shrink(1).MinHeight(0).Children(func() {
					a.aiImportList(c, im)
				})
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					hint := tr("一条都没勾")
					if im.msg != "" {
						hint = im.msg
					} else if im.count() > 0 {
						hint = tr("跟已有服务重复的不会再加一遍")
					}
					ui.Text(c, hint).FontSize(12).TextColor(t.TextMuted).Grow(1).Shrink(1)
					if ui.Button(c.Key("ai.imp.cancel"), tr("取消")).Clicked() {
						im.open = false
					}
					n := im.count()
					label := tr("导入")
					if n > 0 {
						label = fmt.Sprintf(tr("导入 %d 条"), n)
					}
					if ui.PrimaryButton(c.Key("ai.imp.go"), label).Disabled(n == 0).Clicked() {
						a.aiApplyImport()
					}
				})
			})
		})
	})
}

func (a *App) aiApplyImport() {
	im := &a.aiSet.imp
	added, err := importer.ApplyExternalAI(a.st, im.chosen())
	if err != nil {
		im.msg = err.Error()
		return
	}
	im.open = false
	if im.onDone != nil {
		im.onDone(added)
	}
	a.invalidate()
}

func aiCheck(c *ui.Context, key string, state int, label string) bool {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).Size(16, 16).Radius(4).AlignItems(ui.Center).Justify(ui.Center).Label(label).Role(ui.RoleCheckBox).Checked(state == 2).Shrink(0)
	if state == 0 {
		b.Border(1.2, t.Border).Background(t.Surface)
	} else {
		b.Background(t.Accent)
	}
	b.Children(func() {
		switch state {
		case 2:
			ui.Icon(c, icons.Get("check")).FontSize(11).TextColor(t.AccentText)
		case 1:
			ui.Box(c).Size(7, 1.6).Radius(1).Background(t.AccentText)
		}
	})
	return b.Clicked()
}

func (a *App) aiImportList(c *ui.Context, im *aiImportState) {
	t := c.Theme()
	if im.loading {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(16, 2).Children(func() {
			ui.Spinner(c).Size(14, 14)
			ui.Text(c, tr("正在找这台电脑上的模型配置…")).FontSize(12.5).TextColor(t.TextMuted)
		})
		return
	}
	if len(im.srcs) == 0 {
		ui.Text(c, tr("这台电脑上没找到 CC Switch 或 magpie 的模型配置。")).FontSize(12.5).TextColor(t.TextMuted).Padding(16, 2)
		return
	}
	ui.Column(c).FillWidth().Gap(14).Children(func() {
		for _, src := range im.srcs {
			src := src
			ui.Column(c).FillWidth().Gap(6).Children(func() {
				picked := 0
				for _, p := range src.Providers {
					if im.picked[aiPickKey(src.ID, p.ID)] {
						picked++
					}
				}
				state := 0
				if picked > 0 {
					state = 1
					if picked == len(src.Providers) {
						state = 2
					}
				}
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Padding(0, 2).Children(func() {
					if len(src.Providers) > 0 && aiCheck(c, "ai.imp.all."+src.ID, state, src.Name) {
						on := state != 2
						for _, p := range src.Providers {
							im.picked[aiPickKey(src.ID, p.ID)] = on
						}
					}
					ui.Text(c, src.Name).FontSize(13).FontWeight(600)
					total := len(src.Providers) + src.SkippedCount()
					cnt := fmt.Sprintf(tr("%d 条"), total)
					if src.SkippedCount() > 0 {
						cnt = fmt.Sprintf(tr("%d 条，能导 %d 条"), total, len(src.Providers))
					}
					ui.Text(c, cnt).FontSize(12).TextColor(t.TextMuted)
					ui.Spacer(c)
					if picked > 0 {
						ui.Text(c, fmt.Sprintf(tr("勾了 %d 条"), picked)).FontSize(12).TextColor(t.TextMuted)
					}
				})
				ui.Column(c).FillWidth().Background(t.Surface).Border(1, t.Border).Radius(10).Clip().Children(func() {
					for i, p := range src.Providers {
						if i > 0 {
							a.settingsRowSep(c)
						}
						a.aiImportRow(c, im, src, p)
					}
					if len(src.Skipped) > 0 {
						if len(src.Providers) > 0 {
							a.settingsRowSep(c)
						}
						ui.Column(c).FillWidth().Gap(2).Padding(8, 12, 9, 38).Background(colorMix(t.Surface, t.Text, 0.025)).Children(func() {
							ui.Text(c, fmt.Sprintf(tr("导不了的 · %d 条"), src.SkippedCount())).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted).Margin(0, 0, 2, 0)
							for _, sk := range src.Skipped {
								ui.RichText(c,
									ui.Span{Text: strings.Join(sk.Names, "、"), Color: colorMix(t.Surface, t.Text, 0.42)},
									ui.Span{Text: "：" + tr(sk.Reason), Color: t.TextMuted},
								).FontSize(12).LineHeight(1.5)
							}
						})
					}
				})
			})
		}
	})
}

func (a *App) aiImportRow(c *ui.Context, im *aiImportState, src importer.ExternalAISource, p aichat.Provider) {
	t := c.Theme()
	k := aiPickKey(src.ID, p.ID)
	on := im.picked[k]
	state := 0
	if on {
		state = 2
	}
	row := ui.ButtonBase(c.Key("ai.imp.row."+src.ID+"."+p.ID)).FillWidth().Padding(8, 12).Gap(10).AlignItems(ui.Start).Label(aiSvcTitle(p))
	hovered := row.Hovered()
	if hovered {
		row.Background(t.SurfaceHover)
	}
	hoverFade(row, hovered)
	row.Children(func() {
		ui.Box(c).Margin(1, 0, 0, 0).Children(func() {
			if aiCheck(c, "ai.imp.ck."+src.ID+"."+p.ID, state, aiSvcTitle(p)) {
				im.picked[k] = !on
			}
		})
		aiProviderIcon(c, p, 16)
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(1).Children(func() {
			ui.Text(c, aiSvcTitle(p)).FontSize(13).LineHeight(1.38)
			host := aiSvcHost(p.BaseURL)
			if aiIsLocal(p.BaseURL) {
				host = tr("本机") + " " + host
			}
			key := tr("密钥已填")
			if strings.TrimSpace(p.Key) == "" {
				key = tr("没有密钥")
			}
			ui.RichText(c,
				ui.Span{Text: aiProtoName(p.Protocol), Color: t.Text},
				ui.Span{Text: fmt.Sprintf(" · %s · "+tr("%d 个模型")+" · %s", host, len(p.Models), key), Color: t.TextMuted},
			).FontSize(12).LineHeight(1.42).SingleLine()
			if src.ID == "magpie" {
				ui.Row(c).Gap(5).AlignItems(ui.Center).Margin(2, 0, 0, 0).Children(func() {
					icon, col, msg := "info", t.TextMuted, tr("magpie 要开着才连得上")
					if src.Offline {
						icon, col, msg = "circle-alert", t.Warning, tr("magpie 现在没开，账号登录的模型没列进来")
					}
					ui.Icon(c, icons.Get(icon)).FontSize(12).TextColor(col)
					ui.Text(c, msg).FontSize(12).TextColor(col)
				})
			}
		})
	})
	if row.Clicked() {
		im.picked[k] = !on
	}
}

var detectExternalAI = importer.DetectExternalAI
