package app

import (
	"fmt"
	"strconv"
	"strings"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/aichat"
)

type aiReadingState struct {
	once          sync.Once
	sysPrompt     *ui.Signal[string]
	lang          *ui.Signal[string]
	budget        *ui.Signal[string]
	followUps     *ui.Signal[bool]
	prompts       *ui.Signal[[]aichat.QuickPrompt]
	addingPrompt  *ui.Signal[bool]
	promptName    *ui.Signal[string]
	promptContent *ui.Signal[string]
	hasCustom     *ui.Signal[bool]
}

func (rs *aiReadingState) init() {
	rs.once.Do(func() {
		rs.sysPrompt = ui.NewSignal("")
		rs.lang = ui.NewSignal("")
		rs.budget = ui.NewSignal("")
		rs.followUps = ui.NewSignal(true)
		rs.prompts = ui.NewSignalFunc([]aichat.QuickPrompt(nil), func(a, b []aichat.QuickPrompt) bool {
			return aichat.EncodeQuickPrompts(a) == aichat.EncodeQuickPrompts(b)
		})
		rs.addingPrompt = ui.NewSignal(false)
		rs.promptName = ui.NewSignal("")
		rs.promptContent = ui.NewSignal("")
		rs.hasCustom = ui.NewSignal(false)
	})
}

type aiSelectOption struct {
	code  string
	label string
}

var aiLanguageOptions = []aiSelectOption{
	{code: "", label: "跟提问一致"},
	{code: "zh-CN", label: "简体中文"},
	{code: "zh-TW", label: "繁體中文"},
	{code: "en", label: "English"},
	{code: "ja", label: "日本語"},
}

var aiBudgetOptions = []aiSelectOption{
	{code: "30000", label: "30,000 字"},
	{code: "60000", label: "60,000 字（默认）"},
	{code: "120000", label: "120,000 字"},
	{code: "200000", label: "200,000 字"},
}

func aiOptionLabel(opts []aiSelectOption, code string) string {
	for _, o := range opts {
		if o.code == code {
			return tr(o.label)
		}
	}
	return tr(opts[0].label)
}

func aiOptionCode(opts []aiSelectOption, label string) string {
	for _, o := range opts {
		if tr(o.label) == label || o.label == label {
			return o.code
		}
	}
	return opts[0].code
}

func aiOptionLabels(opts []aiSelectOption) []string {
	out := make([]string, len(opts))
	for i, o := range opts {
		out[i] = tr(o.label)
	}
	return out
}

func (a *App) aiSyncReadingState() {
	rs := &a.aiState().reading
	rs.init()
	if a.st == nil {
		return
	}
	if cur := a.st.Pref(aichat.PrefSystemPrompt, ""); rs.sysPrompt.Peek() != cur {
		rs.sysPrompt.Set(cur)
	}
	langLabel := aiOptionLabel(aiLanguageOptions, a.st.Pref(aichat.PrefLanguage, ""))
	if rs.lang.Peek() != langLabel {
		rs.lang.Set(langLabel)
	}
	budgetCode := strconv.Itoa(aichat.ParseTextBudget(a.st.Pref(aichat.PrefTextBudget, "")))
	budgetLabel := aiOptionLabel(aiBudgetOptions, budgetCode)
	if rs.budget.Peek() != budgetLabel {
		rs.budget.Set(budgetLabel)
	}
	fu := a.st.PrefBool(aichat.PrefFollowUps, true)
	if rs.followUps.Peek() != fu {
		rs.followUps.Set(fu)
	}
	raw := a.st.Pref(aichat.PrefPrompts, "")
	custom := aichat.ParseQuickPrompts(raw)
	rs.hasCustom.Set(len(custom) > 0)
	if len(custom) > 0 {
		rs.prompts.Set(custom)
	} else {
		defs := aichat.DefaultQuickPrompts()
		for i := range defs {
			defs[i].Name = tr(defs[i].Name)
			defs[i].Content = tr(defs[i].Content)
		}
		rs.prompts.Set(defs)
	}
}

func (a *App) aiSaveQuickPrompts(ps []aichat.QuickPrompt) {
	if a.st == nil {
		return
	}
	a.st.SetPref(aichat.PrefPrompts, aichat.EncodeQuickPrompts(ps))
	bumpRev(a.aiState().rev)
}

func (a *App) aiResetQuickPrompts() {
	if a.st == nil {
		return
	}
	a.st.SetPref(aichat.PrefPrompts, "")
	bumpRev(a.aiState().rev)
}

func (a *App) aiReadingSettings() {
	st := a.aiState()
	rs := &st.reading
	sg := a.sig()

	ui.Watch(func() int { return sg.prefsRev.Get() + st.rev.Get() }, func(int, int) {
		a.aiSyncReadingState()
	})

	a.settingsCap(tr("快捷指令"), func() {
		ui.Text(func() string {
			return fmt.Sprintf(tr("%d 条"), len(rs.prompts.Get()))
		}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.FontFeatures("tnum"))
		ui.Show(rs.hasCustom, func() {
			ui.Button(tr("恢复默认")).OnClick(a.aiResetQuickPrompts)
		})
		ui.Show(func() bool { return !rs.addingPrompt.Get() }, func() {
			ui.Button(tr("添加快捷指令")).OnClick(func() {
				st.open.Set("")
				st.adding.Set(false)
				rs.promptName.Set("")
				rs.promptContent.Set("")
				rs.addingPrompt.Set(true)
			})
		})
	})
	a.settingsCard(func() {
		ui.Show(rs.addingPrompt, func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(spacePair, spaceInset), s.Gap(spaceGroup)).Children(func() {
				aiFormField(tr("指令名称"), func() {
					ui.TextInput(rs.promptName).Placeholder(tr("比如：总结全文")).Style(s.Width(s.Fill)).Label(tr("指令名称"))
				}, "")
				aiFormField(tr("指令内容"), func() {
					ui.TextArea(rs.promptContent).Lines(2, 4).Placeholder(tr("点一下就会发送给 AI 的提示词")).Style(s.Width(s.Fill), s.FontSize(12.5)).Label(tr("指令内容"))
				}, "")
				ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Padding(spaceTight, 0, 0, aiFormLabelWidth+spacePair)).Children(func() {
					ui.PrimaryButton(tr("保存指令")).Disabled(func() bool {
						return strings.TrimSpace(rs.promptName.Get()) == "" && strings.TrimSpace(rs.promptContent.Get()) == ""
					}).OnClick(func() {
						name := strings.TrimSpace(rs.promptName.Peek())
						content := strings.TrimSpace(rs.promptContent.Peek())
						if name == "" && content == "" {
							return
						}
						cur := append([]aichat.QuickPrompt(nil), rs.prompts.Peek()...)
						cur = append(cur, aichat.QuickPrompt{Name: name, Content: content})
						rs.promptName.Set("")
						rs.promptContent.Set("")
						rs.addingPrompt.Set(false)
						a.aiSaveQuickPrompts(cur)
					})
					ui.Button(tr("取消")).OnClick(func() {
						rs.promptName.Set("")
						rs.promptContent.Set("")
						rs.addingPrompt.Set(false)
					})
				})
			})
			ui.Show(func() bool { return len(rs.prompts.Get()) > 0 }, func() {
				a.settingsRowSep()
			})
		})
		ui.For(rs.prompts, func(p aichat.QuickPrompt) string { return p.ID }, func(p aichat.QuickPrompt) {
			ui.Show(func() bool {
				list := rs.prompts.Get()
				return len(list) > 0 && list[0].ID != p.ID
			}, func() {
				a.settingsRowSep()
			})
			prompt := p
			ui.Row().Style(s.Width(s.Fill), s.Padding(spaceGroup, spaceInset), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(spaceHair)).Children(func() {
					ui.Text(prompt.Name).Style(s.FontSize(settingsRowLabel), s.SingleLine(true))
					if prompt.Content != prompt.Name {
						ui.Text(prompt.Content).Style(s.FontSize(settingsRowDesc), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					}
				})
				ui.ButtonBase().Label(trf("删除 %s", prompt.Name)).Tooltip(tr("删除")).OnClick(func() {
					cur := rs.prompts.Peek()
					next := make([]aichat.QuickPrompt, 0, len(cur))
					for _, x := range cur {
						if x.ID != prompt.ID {
							next = append(next, x)
						}
					}
					a.aiSaveQuickPrompts(next)
				}).Style(
					s.Height(26), s.Padding(0, spaceGroup), s.Radius(6),
					hoverFade(s.Background(s.Palette.Danger.Alpha(0.08))),
				).Children(func() {
					ui.Text(tr("删除")).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
				})
			})
		})
	})

	a.settingsCap(tr("阅读与回答"), nil)
	a.settingsCard(func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(spaceGroup, spaceInset), s.Gap(spaceInset), s.Align(s.Center)).Children(func() {
			ui.Row().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(spaceHair)).Children(func() {
					ui.Text(tr("回答语言")).Style(s.FontSize(settingsRowLabel))
					ui.Text(tr("承接 LLM for Zotero 与 Awesome GPT 的回复语言偏好")).Style(s.FontSize(settingsRowDesc), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				})
				marginSelect(rs.lang, func() []string { return aiOptionLabels(aiLanguageOptions) }).
					Style(s.MinWidth(148)).
					Label(tr("回答语言")).
					OnChange(func() {
						if a.st != nil {
							a.st.SetPref(aichat.PrefLanguage, aiOptionCode(aiLanguageOptions, rs.lang.Peek()))
						}
					})
			})
			ui.Row().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(spaceHair)).Children(func() {
					ui.Text(tr("正文上限")).Style(s.FontSize(settingsRowLabel))
					ui.Text(tr("单次问答最多带入多少字文献正文")).Style(s.FontSize(settingsRowDesc), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				})
				marginSelect(rs.budget, func() []string { return aiOptionLabels(aiBudgetOptions) }).
					Style(s.MinWidth(148)).
					Label(tr("正文上限")).
					OnChange(func() {
						if a.st != nil {
							a.st.SetPref(aichat.PrefTextBudget, aiOptionCode(aiBudgetOptions, rs.budget.Peek()))
						}
					})
			})
		})
		a.settingsRowSep()
		a.settingsRow(tr("生成追问建议"), tr("每次回答后给出 3 个可点击的延伸问题"), func() {
			ui.Switch(rs.followUps, "").Label(tr("生成追问建议")).OnChange(func() {
				if a.st != nil {
					a.st.SetPref(aichat.PrefFollowUps, strconv.FormatBool(rs.followUps.Peek()))
				}
			})
		})
		a.settingsRowSep()
		ui.Column().Style(s.Width(s.Fill), s.Padding(spaceGroup, spaceInset), s.Gap(spaceTight)).Children(func() {
			ui.TextArea(rs.sysPrompt).
				Lines(2, 5).
				Placeholder(tr("比如：先给核心结论，推导公式时保留关键步骤")).
				Label(tr("系统提示词")).
				OnChange(func() {
					if a.st != nil {
						a.st.SetPref(aichat.PrefSystemPrompt, rs.sysPrompt.Peek())
					}
				}).
				Style(s.Width(s.Fill), s.FontSize(12.5), s.Order(3))
			ui.Text(tr("系统提示词")).AccessHidden(true).Style(s.FontSize(settingsRowLabel), s.Order(1))
			ui.Text(tr("附加给 AI 的阅读角色、回答风格或公式推导要求")).Style(s.FontSize(settingsRowDesc), s.TextColor(s.Palette.TextMuted), s.Order(2))
		})
	})
}
