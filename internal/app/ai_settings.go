package app

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/aichat"
	"gotero/internal/aiicons"
	"gotero/internal/icons"
	"gotero/internal/importer"
)

const (
	aiCheckSize        = 16
	aiProviderIconSize = 18
	aiFormLabelWidth   = 64
)

type aiSvcTest struct {
	busy bool
	ok   bool
	msg  string
}

type aiSvcForm struct {
	id       string
	autoName string
	name     *ui.Signal[string]
	base     *ui.Signal[string]
	models   *ui.Signal[string]
	temp     *ui.Signal[string]
	key      *ui.Signal[string]
	proto    *ui.Signal[int]
	hasKey   *ui.Signal[bool]
	icon     *ui.Signal[string]
	iconBusy *ui.Signal[bool]
	iconMsg  *ui.Signal[string]
}

type aiSettingsState struct {
	once   sync.Once
	open   *ui.Signal[string]
	adding *ui.Signal[bool]
	model  *ui.Signal[string]
	rev    *ui.Signal[int]
	ids    *ui.Signal[[]string]
	form   aiSvcForm
	tests  map[string]*aiSvcTest

	reading aiReadingState
	imp     aiImportState
}

type aiImportState struct {
	once      sync.Once
	openSig   *ui.Signal[bool]
	loadSig   *ui.Signal[bool]
	rev       *ui.Signal[int]
	open      bool
	loading   bool
	srcs      []importer.ExternalAISource
	picked    map[string]bool
	msg       string
	onDone    func(n int)
	detectSeq int
}

func (im *aiImportState) init() {
	im.once.Do(func() {
		im.openSig = ui.NewSignal(im.open)
		im.loadSig = ui.NewSignal(im.loading)
		im.rev = ui.NewSignal(0)
		if im.picked == nil {
			im.picked = map[string]bool{}
		}
	})
}

func (im *aiImportState) setOpen(v bool) {
	im.init()
	im.open = v
	im.openSig.Set(v)
}

func (im *aiImportState) setLoading(v bool) {
	im.init()
	im.loading = v
	im.loadSig.Set(v)
}

func (st *aiSettingsState) init() {
	st.once.Do(func() {
		st.open = ui.NewSignal("")
		st.adding = ui.NewSignal(false)
		st.model = ui.NewSignal("")
		st.rev = ui.NewSignal(0)
		st.ids = ui.NewSignalFunc([]string(nil), slices.Equal)
		st.tests = map[string]*aiSvcTest{}
		st.form = aiSvcForm{
			name:     ui.NewSignal(""),
			base:     ui.NewSignal(""),
			models:   ui.NewSignal(""),
			temp:     ui.NewSignal(""),
			key:      ui.NewSignal(""),
			proto:    ui.NewSignal(0),
			hasKey:   ui.NewSignal(false),
			icon:     ui.NewSignal(""),
			iconBusy: ui.NewSignal(false),
			iconMsg:  ui.NewSignal(""),
		}
	})
	st.reading.init()
	st.imp.init()
}

func (a *App) aiState() *aiSettingsState {
	a.aiSet.init()
	return &a.aiSet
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
}

func (a *App) aiProviders() []aichat.Provider {
	if a.st == nil {
		return nil
	}
	return aichat.ParseProviders(a.st.Pref(aichat.PrefProviders, ""))
}

func (a *App) aiProviderByID(id string) (aichat.Provider, bool) {
	for _, p := range a.aiProviders() {
		if p.ID == id {
			return p, true
		}
	}
	return aichat.Provider{}, false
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
	bumpRev(a.aiState().rev)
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
	auto := aiNameFromBase(f.base.Peek())
	curName := f.name.Peek()
	if strings.TrimSpace(curName) == "" || curName == f.autoName {
		f.name.Set(auto)
	}
	f.autoName = auto
}

func formatAITemp(t float64) string {
	if t <= 0 {
		return ""
	}
	return strconv.FormatFloat(t, 'f', -1, 64)
}

func parseAITemp(raw string, fallback float64) float64 {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v < 0 || v > 2 {
		return fallback
	}
	return v
}

func (f *aiSvcForm) reset(p *aichat.Provider) {
	if p == nil {
		f.id = ""
		f.autoName = ""
		f.name.Set("")
		f.base.Set("")
		f.models.Set("")
		f.temp.Set("")
		f.key.Set("")
		f.proto.Set(0)
		f.hasKey.Set(false)
		f.icon.Set("")
		f.iconBusy.Set(false)
		f.iconMsg.Set("")
		return
	}
	f.id = p.ID
	f.autoName = aiNameFromBase(p.BaseURL)
	f.name.Set(aiSvcTitle(*p))
	f.base.Set(p.BaseURL)
	f.models.Set(strings.Join(p.Models, ", "))
	f.temp.Set(formatAITemp(p.Temperature))
	f.key.Set("")
	f.proto.Set(aiProtoIndex(p.Protocol))
	f.hasKey.Set(strings.TrimSpace(p.Key) != "")
	f.icon.Set(p.Icon)
	f.iconBusy.Set(false)
	f.iconMsg.Set("")
}

func aiIsLocal(base string) bool {
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil {
		return false
	}
	h := u.Hostname()
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

func aiProviderIcon(p aichat.Provider, size float32) {
	if !aiicons.Show(aiGroupIcon(p), size) {
		ui.Box().Style(s.Width(size), s.Height(size), s.NoShrink(true))
	}
}

func (a *App) settingsAI() {
	st := a.aiState()
	sg := a.sig()

	ui.Watch(func() int { return sg.prefsRev.Get() + st.rev.Get() }, func(int, int) {
		ps := a.aiProviders()
		ids := make([]string, len(ps))
		for i, p := range ps {
			ids[i] = p.ID
		}
		st.ids.Set(ids)
		_, _, curModel := a.aiDefaultOptions(ps)
		st.model.Set(curModel)
	})

	ui.Show(func() bool {
		sg.prefsRev.Get()
		st.rev.Get()
		return a.st == nil || a.st.PrefBool(prefAIOn, true)
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(spaceGroup)).Children(func() {
			ui.Show(func() bool { return len(st.ids.Get()) > 0 }, func() {
				a.settingsCap(tr("默认模型"), nil)
				a.settingsCard(func() {
					a.settingsRow(tr("新对话用哪个模型"), tr("在问答栏里随时可以换"), func() {
						a.aiDefaultSelect()
					})
				})
			})

			a.settingsCap(tr("模型服务"), func() {
				ui.Show(func() bool { return len(st.ids.Get()) > 0 }, func() {
					ui.Text(func() string {
						return fmt.Sprintf(tr("%d 个"), len(st.ids.Get()))
					}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.FontFeatures("tnum"))
				})
				ui.Button(tr("从其他工具导入…")).OnClick(func() {
					a.aiOpenImport(nil)
				})
			})

			a.settingsCard(func() {
				ui.For(st.ids, func(id string) string { return id }, func(id string) {
					ui.Show(func() bool {
						ids := st.ids.Get()
						return len(ids) > 0 && ids[0] != id
					}, func() {
						a.settingsRowSep()
					})
					a.aiSvcRow(id)
					ui.Show(func() bool { return st.open.Get() == id && !st.adding.Get() }, func() {
						a.aiSvcEditor(false)
					})
				})
				ui.Show(func() bool { return len(st.ids.Get()) > 0 }, func() {
					a.settingsRowSep()
				})
				ui.Show(st.adding, func() {
					a.aiSvcEditor(true)
				}, func() {
					ui.Row().Style(s.Width(s.Fill), s.Padding(spaceGroup, spaceGroup)).Children(func() {
						ui.ButtonBase().Style(
							s.Height(28), s.Padding(0, spaceGroup), s.Radius(6), s.Gap(spaceTight), s.Align(s.Center),
							hoverFade(s.Background(s.Palette.SurfaceHover)),
						).Label(tr("添加服务")).OnClick(func() {
							st.adding.Set(true)
							st.open.Set("")
							st.form.reset(nil)
						}).Children(func() {
							ui.Icon(icons.Get("plus")).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
							ui.Text(tr("添加服务")).Style(s.FontSize(12.5))
						})
					})
				})
			})

			ui.Text(tr("从 LLM for Zotero 和 Awesome GPT 搬来的配置都在这里。密钥不会显示出来。")).
				Style(s.FontSize(12), s.LineHeight(1.42), s.TextColor(s.Palette.TextMuted), s.Padding(spacePair, spaceTight))
			a.aiReadingSettings()
			a.aiImportDialog()
		})
	})
}

func (a *App) aiDefaultOptions(ps []aichat.Provider) (labels, sels []string, cur string) {
	if a.st == nil {
		return nil, nil, ""
	}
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
	return labels, sels, cur
}

func (a *App) aiDefaultSelect() {
	st := a.aiState()
	hasUsable := func() bool {
		st.rev.Get()
		a.sig().prefsRev.Get()
		for _, p := range a.aiProviders() {
			if p.Usable() {
				return true
			}
		}
		return false
	}
	ui.Show(hasUsable, func() {
		marginSelect(st.model, func() []string {
			labels, _, _ := a.aiDefaultOptions(a.aiProviders())
			return labels
		}).Style(s.MinWidth(236)).Label(tr("新对话用哪个模型")).OnChange(func() {
			labels, sels, _ := a.aiDefaultOptions(a.aiProviders())
			chosen := st.model.Peek()
			for i, l := range labels {
				if l == chosen {
					a.st.SetPref(aichat.PrefDefault, sels[i])
					break
				}
			}
		})
	}, func() {
		ui.Text(tr("还没有能用的服务")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	})
}

func (a *App) aiSvcStatus(id string) {
	st := a.aiState()
	statusInfo := func() (s.Color, string) {
		st.rev.Get()
		p, ok := a.aiProviderByID(id)
		if !ok {
			return s.Palette.TextMuted.Alpha(0.5), ""
		}
		if tst := st.tests[p.ID]; tst != nil && !tst.busy {
			if tst.ok {
				return s.Palette.Success, tr("可用")
			}
			return s.Palette.Danger, tr("连不上")
		}
		if strings.TrimSpace(p.Key) == "" && !aiIsLocal(p.BaseURL) {
			return s.Palette.Warning, tr("缺密钥")
		}
		if !p.Usable() {
			return s.Palette.Warning, tr("缺模型名")
		}
		return s.Palette.TextMuted.Alpha(0.5), tr("未测试")
	}
	ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
		ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4),
			s.Background(func() s.Color { c, _ := statusInfo(); return c }))
		ui.Text(func() string { _, text := statusInfo(); return text }).
			Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	})
}

func (a *App) aiSvcRow(id string) {
	st := a.aiState()
	sg := a.sig()
	open := func() bool { return st.open.Get() == id && !st.adding.Get() }
	isDefault := func() bool {
		st.rev.Get()
		sg.prefsRev.Get()
		ps := a.aiProviders()
		def, _, _ := aichat.Resolve(ps, a.st.Pref(aichat.PrefDefault, ""))
		return def.ID == id
	}
	getP := func() (aichat.Provider, bool) {
		st.rev.Get()
		return a.aiProviderByID(id)
	}

	ui.ButtonBase().Style(
		s.Width(s.Fill), s.Padding(spaceGroup, spaceInset), s.MinHeight(48), s.Gap(spaceGroup), s.Align(s.Center),
		s.Dynamic(func() s.Attr {
			if !open() {
				return s.Hover(s.Background(s.Palette.SurfaceHover))
			}
			return s.Attr{}
		}),
	).Label(func() string {
		if p, ok := getP(); ok {
			return aiSvcTitle(p)
		}
		return id
	}).OnClick(func() {
		if st.open.Peek() == id && !st.adding.Peek() {
			st.open.Set("")
			return
		}
		p, ok := a.aiProviderByID(id)
		if !ok {
			return
		}
		st.adding.Set(false)
		st.open.Set(p.ID)
		st.form.reset(&p)
	}).Children(func() {
		ui.Dynamic(func() {
			if p, ok := getP(); ok {
				aiProviderIcon(p, aiProviderIconSize)
			}
		})
		ui.Column().Style(s.Gap(spaceTight), s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
			ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				ui.Text(func() string {
					if p, ok := getP(); ok {
						return aiSvcTitle(p)
					}
					return ""
				}).Style(s.FontSize(settingsRowLabel), s.SingleLine(true), s.Shrink(1))
				ui.Show(isDefault, func() {
					ui.Text(tr("默认")).Style(
						s.FontSize(10.5), s.TextColor(s.Palette.Accent),
						s.Background(s.Palette.Accent.Alpha(0.1)), s.Padding(0, spaceTight), s.Radius(4),
					)
				})
			})
			ui.Text(func() string {
				if p, ok := getP(); ok {
					return aiSvcHost(p.BaseURL) + " · " + aiProtoName(p.Protocol) + " · " + fmt.Sprintf(tr("%d 个模型"), len(p.Models))
				}
				return ""
			}).Style(s.FontSize(settingsRowDesc), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		})
		a.aiSvcStatus(id)
		ui.Dynamic(func() {
			chev := "chevron-right"
			if open() {
				chev = "chevron-down"
			}
			ui.Icon(icons.Get(chev)).Style(s.FontSize(16), s.TextColor(s.Palette.TextMuted))
		})
	})
}

func aiFormField[H ui.StringValue](label string, body func(), hint H) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(spacePair), s.Align(s.Start)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(spaceTight), s.Order(2)).Children(func() {
			body()
			ui.Text(hint).Style(s.FontSize(11.5), s.LineHeight(1.4), s.TextColor(s.Palette.TextMuted))
		})
		ui.Text(label).AccessHidden(true).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted), s.Width(aiFormLabelWidth), s.Margin(spaceTight, 0, 0, 0), s.NoShrink(true), s.Order(1))
	})
}

func (f aiSvcForm) buildProvider(old aichat.Provider, name, base, models, temp, key, icon string, proto int) aichat.Provider {
	p := old
	p.Name = strings.TrimSpace(name)
	if p.Name == "" {
		p.Name = aiNameFromBase(base)
	}
	p.BaseURL = strings.TrimRight(strings.TrimSpace(base), "/")
	p.Protocol = aiProtos[proto]
	p.Models = nil
	for _, m := range strings.FieldsFunc(models, func(r rune) bool { return r == ',' || r == '，' || r == '\n' || r == ' ' }) {
		if m = strings.TrimSpace(m); m != "" {
			p.Models = append(p.Models, m)
		}
	}
	p.Temperature = parseAITemp(temp, old.Temperature)
	if k := strings.TrimSpace(key); k != "" {
		p.Key = k
	}
	p.Icon = icon
	return p
}

func (f aiSvcForm) provider(old aichat.Provider) aichat.Provider {
	return f.buildProvider(old, f.name.Peek(), f.base.Peek(), f.models.Peek(), f.temp.Peek(), f.key.Peek(), f.icon.Peek(), f.proto.Peek())
}

func (f aiSvcForm) providerRead(old aichat.Provider) aichat.Provider {
	return f.buildProvider(old, f.name.Get(), f.base.Get(), f.models.Get(), f.temp.Get(), f.key.Peek(), f.icon.Get(), f.proto.Get())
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

func (a *App) aiSvcEditor(adding bool) {
	st := a.aiState()
	f := &st.form
	saveIfEdit := func() {
		if !adding {
			a.aiSaveFormIfChanged()
		}
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Padding(spaceTight, spaceInset, spacePair, spaceInset+aiProviderIconSize+spaceGroup)).Children(func() {
		if adding {
			ui.Text(tr("添加服务")).Style(s.FontSize(13), s.FontWeight(500), s.Margin(spaceTight, 0, 0, 0))
		}
		aiFormField(tr("名字"), func() {
			ui.TextInput(f.name).Placeholder(func() string { return aiNameFromBase(f.base.Get()) }).
				OnChange(saveIfEdit).Style(s.Width(s.Fill)).Label(tr("名字"))
		}, tr("按接口地址自动填的，可以改"))
		aiFormField(tr("接口地址"), func() {
			in := ui.TextInput(f.base).Placeholder("https://api.example.com/v1").OnChange(func() {
				f.syncName()
				saveIfEdit()
			})
			if adding {
				in.AutoFocus()
			}
			in.Style(s.Width(s.Fill)).Label(tr("接口地址"))
		}, map[bool]string{true: tr("一般以 /v1 结尾，服务商的文档里有"), false: ""}[adding])
		a.aiIconField(f, adding)
		aiFormField(tr("协议"), func() {
			ui.Segmented(f.proto, tr(aiProtoLabels[0]), tr(aiProtoLabels[1]), tr(aiProtoLabels[2])).
				Label(tr("协议")).OnChange(saveIfEdit)
		}, map[bool]string{true: tr("不确定就选「对话接口」，大多数服务都支持"), false: ""}[adding])
		aiFormField(tr("模型"), func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				ui.TextInput(f.models).Placeholder(tr("比如 gpt-5.4")).
					OnChange(saveIfEdit).Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Order(1)).Label(tr("模型"))
				ui.TextInput(f.temp).Placeholder(tr("默认（如 0.3）")).
					OnChange(saveIfEdit).Style(s.Width(116), s.NoShrink(true), s.Order(3)).Label(tr("温度"))
				ui.Text(tr("温度")).AccessHidden(true).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted), s.NoShrink(true), s.Order(2))
			})
		}, tr("几个都行，用逗号隔开；温度留空用默认值，0 更稳，1 更发散"))
		aiFormField(tr("密钥"), func() {
			ui.Show(func() bool { return f.hasKey.Get() && !adding }, func() {
				ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
					ui.Text(tr("已设置")).Style(s.FontSize(12.5))
					ui.Button(tr("换一个…")).OnClick(func() {
						f.hasKey.Set(false)
					})
				})
			}, func() {
				ui.TextInput(f.key).Password(true).Placeholder(tr("粘贴密钥")).
					OnChange(saveIfEdit).Style(s.Width(s.Fill)).Label(tr("密钥"))
			})
		}, "")

		getTest := func() *aiSvcTest {
			st.rev.Get()
			if adding {
				return st.tests[""]
			}
			return st.tests[f.id]
		}
		ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Center), s.Padding(spaceTight, 0, 0, aiFormLabelWidth+spacePair)).Children(func() {
			if adding {
				ui.PrimaryButton(tr("测试并保存")).Disabled(func() bool {
					tst := getTest()
					return strings.TrimSpace(f.base.Get()) == "" || strings.TrimSpace(f.models.Get()) == "" || (tst != nil && tst.busy)
				}).OnClick(func() {
					a.aiTestForm(true)
				})
				ui.Button(tr("取消")).OnClick(func() {
					st.adding.Set(false)
					delete(st.tests, "")
					bumpRev(st.rev)
				})
			} else {
				ui.Button(tr("测试连接")).Disabled(func() bool {
					tst := getTest()
					return tst != nil && tst.busy
				}).OnClick(func() {
					a.aiSaveForm()
					a.aiTestForm(false)
				})
			}

			ui.Show(func() bool { return getTest() != nil }, func() {
				testColor := func() s.Color {
					tst := getTest()
					if tst == nil || tst.busy {
						return s.Palette.TextMuted
					}
					if tst.ok {
						return s.Palette.Success
					}
					return s.Palette.Danger
				}
				testMsg := func() string {
					tst := getTest()
					if tst == nil {
						return ""
					}
					if tst.busy {
						return tr("正在连接…")
					}
					return tst.msg
				}
				ui.Text(testMsg).Style(s.FontSize(12), s.TextColor(testColor), s.Shrink(1), s.MaxLines(2))
			})
			ui.Spacer()
			if !adding {
				ui.ButtonBase().Style(
					s.Height(28), s.Padding(0, spaceGroup), s.Radius(6),
					hoverFade(s.Background(s.Palette.Danger.Alpha(0.08))),
				).Label(tr("删除")).OnClick(func() {
					a.aiDeleteProvider(f.id)
				}).Children(func() {
					ui.Text(tr("删除")).Style(s.FontSize(12.5), s.TextColor(s.Palette.Danger))
				})
			}
		})
	})
}

func (a *App) aiSaveFormIfChanged() {
	st := a.aiState()
	ps := a.aiProviders()
	for i, p := range ps {
		if p.ID != st.form.id {
			continue
		}
		np := st.form.provider(p)
		if np.Name == p.Name && np.BaseURL == p.BaseURL && np.Protocol == p.Protocol && strings.Join(np.Models, ",") == strings.Join(p.Models, ",") && np.Temperature == p.Temperature && np.Key == p.Key && np.Icon == p.Icon {
			return
		}
		if np.BaseURL == "" || len(np.Models) == 0 {
			return
		}
		ps[i] = np
		if np.Key != p.Key {
			st.form.key.Set("")
			st.form.hasKey.Set(true)
		}
		delete(st.tests, np.ID)
		a.aiSaveProviders(ps)
		return
	}
}

func (a *App) aiSaveForm() { a.aiSaveFormIfChanged() }

func (a *App) aiDeleteProvider(id string) {
	st := a.aiState()
	ps := a.aiProviders()
	out := ps[:0]
	for _, p := range ps {
		if p.ID != id {
			out = append(out, p)
		}
	}
	st.open.Set("")
	delete(st.tests, id)
	a.aiSaveProviders(out)
}

var aiTestClient = &http.Client{Timeout: 30 * time.Second}

func (a *App) aiTestForm(adding bool) {
	st := a.aiState()
	var p aichat.Provider
	key := ""
	if adding {
		p = st.form.provider(aichat.Provider{})
	} else {
		for _, x := range a.aiProviders() {
			if x.ID == st.form.id {
				p = x
				key = x.ID
			}
		}
	}
	if !p.Usable() {
		st.tests[key] = &aiSvcTest{msg: tr("接口地址和模型都要填")}
		bumpRev(st.rev)
		return
	}
	tst := &aiSvcTest{busy: true}
	st.tests[key] = tst
	bumpRev(st.rev)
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
				if strings.TrimSpace(a.st.Pref(aichat.PrefDefault, "")) == "" {
					a.st.SetPref(aichat.PrefDefault, aichat.Selection(p.ID, model))
				}
				st.adding.Set(false)
				st.tests[p.ID] = tst
				delete(st.tests, "")
				a.aiSaveProviders(ps)
				return
			}
			bumpRev(st.rev)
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
	im := &a.aiState().imp
	im.init()
	im.setOpen(true)
	im.setLoading(true)
	im.msg = ""
	im.picked = map[string]bool{}
	im.onDone = onDone
	im.detectSeq++
	seq := im.detectSeq
	bumpRev(im.rev)
	go func() {
		srcs := detectExternalAI()
		a.onUI(func() {
			if im.detectSeq != seq {
				return
			}
			im.srcs = srcs
			im.setLoading(false)
			bumpRev(im.rev)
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

func (a *App) aiImportDialog() {
	im := &a.aiState().imp
	im.init()
	marginDialog(im.openSig, 0.28, func(_, panel ui.Element) {
		panel.Style(
			s.Width(520), s.MaxHeight(600), s.Padding(spaceEdge), s.Radius(12),
			s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Shadow(s.BoxShadow{Y: 12, Blur: 32, Color: s.RGBA(0, 0, 0, 0.18)}),
		).Label(tr("从其他工具导入"))
		panel.Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(spaceInset), s.Grow(1), s.MinHeight(0)).Children(func() {
				ui.Column().Style(s.Gap(spaceTight)).Children(func() {
					ui.Text(tr("从其他工具导入")).Style(s.Font(settingsTitleFont), s.FontSize(17), s.FontWeight(600))
					ui.Text(tr("这台电脑上找到这些模型服务。勾了哪条才加哪条，已有的服务和默认模型不会动。")).
						Style(s.FontSize(12.5), s.LineHeight(1.45), s.TextColor(s.Palette.TextMuted))
				})
				ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Shrink(1), s.MinHeight(0)).Children(func() {
					a.aiImportList(im)
				})
				ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
					ui.Text(func() string {
						im.rev.Get()
						if im.msg != "" {
							return im.msg
						}
						if im.count() > 0 {
							return tr("跟已有服务重复的不会再加一遍")
						}
						return tr("一条都没勾")
					}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.Shrink(1))
					ui.Button(tr("取消")).OnClick(func() {
						im.setOpen(false)
					})
					ui.PrimaryButton(func() string {
						im.rev.Get()
						if n := im.count(); n > 0 {
							return fmt.Sprintf(tr("导入 %d 条"), n)
						}
						return tr("导入")
					}).Disabled(func() bool {
						im.rev.Get()
						return im.count() == 0
					}).OnClick(func() {
						a.aiApplyImport()
					})
				})
			})
		})
	})
}

func (a *App) aiApplyImport() {
	im := &a.aiState().imp
	added, err := importer.ApplyExternalAI(a.st, im.chosen())
	if err != nil {
		im.msg = err.Error()
		bumpRev(im.rev)
		return
	}
	im.setOpen(false)
	if im.onDone != nil {
		im.onDone(added)
	}
	bumpRev(a.aiState().rev)
}

func aiCheck(state func() int, label string, onClick func()) {
	ui.ButtonBase().Style(
		s.Width(aiCheckSize), s.Height(aiCheckSize), s.Radius(4), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		s.Dynamic(func() s.Attr {
			if state() == 0 {
				return s.Of(s.BorderWidth(1.2), s.BorderColor(s.Palette.Border), s.Background(s.Palette.Surface))
			}
			return s.Background(s.Palette.Accent)
		}),
	).Label(label).Role(ui.RoleCheckBox).Checked(func() bool { return state() == 2 }).OnClick(onClick).Children(func() {
		ui.Dynamic(func() {
			switch state() {
			case 2:
				ui.Icon(icons.Get("check")).Style(s.FontSize(11), s.TextColor(s.Palette.AccentText))
			case 1:
				ui.Box().Style(s.Width(7), s.Height(1.6), s.Radius(1), s.Background(s.Palette.AccentText))
			}
		})
	})
}

func (a *App) aiImportList(im *aiImportState) {
	im.init()
	c := ui.Current()
	ui.Show(im.loadSig, func() {
		ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center), s.Padding(spaceInset, spaceTight)).Children(func() {
			ui.Spinner().Style(s.Width(14), s.Height(14))
			ui.Text(tr("正在找这台电脑上的模型配置…")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
		})
	}, func() {
		ui.DynamicOn(im.rev.Get, func(int) {
			if len(im.srcs) == 0 {
				ui.Text(tr("这台电脑上没找到 CC Switch 或 magpie 的模型配置。")).
					Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted), s.Padding(spaceInset, spaceTight))
				return
			}
			ui.Column().Style(s.Width(s.Fill), s.Gap(spaceInset)).Children(func() {
				for _, src := range im.srcs {
					src := src
					ui.Column().Style(s.Width(s.Fill), s.Gap(spaceGroup)).Children(func() {
						pickedCount := func() int {
							im.rev.Get()
							n := 0
							for _, p := range src.Providers {
								if im.picked[aiPickKey(src.ID, p.ID)] {
									n++
								}
							}
							return n
						}
						groupState := func() int {
							n := pickedCount()
							if n == 0 {
								return 0
							}
							if n == len(src.Providers) {
								return 2
							}
							return 1
						}
						ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Center), s.Padding(0, spaceTight)).Children(func() {
							if len(src.Providers) > 0 {
								aiCheck(groupState, src.Name, func() {
									on := groupState() != 2
									for _, p := range src.Providers {
										im.picked[aiPickKey(src.ID, p.ID)] = on
									}
									bumpRev(im.rev)
								})
							}
							ui.Text(src.Name).Style(s.FontSize(13), s.FontWeight(600))
							total := len(src.Providers) + src.SkippedCount()
							cnt := fmt.Sprintf(tr("%d 条"), total)
							if src.SkippedCount() > 0 {
								cnt = fmt.Sprintf(tr("%d 条，能导 %d 条"), total, len(src.Providers))
							}
							ui.Text(cnt).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
							ui.Spacer()
							ui.Show(func() bool { return pickedCount() > 0 }, func() {
								ui.Text(func() string {
									return fmt.Sprintf(tr("勾了 %d 条"), pickedCount())
								}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
							})
						})
						ui.Column().Style(
							s.Width(s.Fill), s.Background(s.Palette.Surface),
							s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(10), s.Overflow(s.Clip),
						).Children(func() {
							for i, p := range src.Providers {
								if i > 0 {
									a.settingsRowSep()
								}
								a.aiImportRow(im, src, p)
							}
							if len(src.Skipped) > 0 {
								if len(src.Providers) > 0 {
									a.settingsRowSep()
								}
								ui.Column().Style(
									s.Width(s.Fill), s.Gap(spaceTight), s.Padding(spaceGroup, spacePair, spaceGroup, spacePair+aiCheckSize+spaceGroup),
									s.Background(func() s.Color {
										t := c.Theme()
										return colorMix(t.Resolve(t.Surface), t.Resolve(t.Text), 0.025)
									}),
								).Children(func() {
									ui.Text(fmt.Sprintf(tr("导不了的 · %d 条"), src.SkippedCount())).
										Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(s.Palette.TextMuted), s.Margin(0, 0, spaceHair, 0))
									for _, sk := range src.Skipped {
										ui.RichText(func() {
											ui.Text(strings.Join(sk.Names, "、")).Style(s.TextColor(func() s.Color {
												t := c.Theme()
												return colorMix(t.Resolve(t.Surface), t.Resolve(t.Text), 0.42)
											}))
											ui.Text("：" + tr(sk.Reason)).Style(s.TextColor(s.Palette.TextMuted))
										}).Style(s.FontSize(12), s.LineHeight(1.5))
									}
								})
							}
						})
					})
				}
			})
		})
	})
}

func (a *App) aiImportRow(im *aiImportState, src importer.ExternalAISource, p aichat.Provider) {
	k := aiPickKey(src.ID, p.ID)
	rowState := func() int {
		im.rev.Get()
		if im.picked[k] {
			return 2
		}
		return 0
	}
	toggle := func() {
		im.picked[k] = !im.picked[k]
		bumpRev(im.rev)
	}
	ui.ButtonBase().Style(
		s.Width(s.Fill), s.Padding(spaceGroup, spacePair), s.Gap(spaceGroup), s.Align(s.Start),
		hoverFade(s.Background(s.Palette.SurfaceHover)),
	).Label(aiSvcTitle(p)).OnClick(toggle).Children(func() {
		ui.Box().Style(s.Margin(0, 0, 0, 0)).Children(func() {
			aiCheck(rowState, aiSvcTitle(p), toggle)
		})
		aiProviderIcon(p, 16)
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(0)).Children(func() {
			ui.Text(aiSvcTitle(p)).Style(s.FontSize(13), s.LineHeight(1.38))
			host := aiSvcHost(p.BaseURL)
			if aiIsLocal(p.BaseURL) {
				host = tr("本机") + " " + host
			}
			key := tr("密钥已填")
			if strings.TrimSpace(p.Key) == "" {
				key = tr("没有密钥")
			}
			ui.RichText(func() {
				ui.Text(aiProtoName(p.Protocol)).Style(s.TextColor(s.Palette.Text))
				ui.Text(fmt.Sprintf(" · %s · "+tr("%d 个模型")+" · %s", host, len(p.Models), key)).Style(s.TextColor(s.Palette.TextMuted))
			}).Style(s.FontSize(12), s.LineHeight(1.42), s.SingleLine(true))
			if src.ID == "magpie" {
				icon, col, msg := "info", s.Palette.TextMuted, tr("magpie 要开着才连得上")
				if src.Offline {
					icon, col, msg = "circle-alert", s.Palette.Warning, tr("magpie 现在没开，账号登录的模型没列进来")
				}
				ui.Row().Style(s.Gap(spaceTight), s.Align(s.Center), s.Margin(spaceHair, 0, 0, 0)).Children(func() {
					ui.Icon(icons.Get(icon)).Style(s.FontSize(12), s.TextColor(col))
					ui.Text(msg).Style(s.FontSize(12), s.TextColor(col))
				})
			}
		})
	})
}

var detectExternalAI = importer.DetectExternalAI
