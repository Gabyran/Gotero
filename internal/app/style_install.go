package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/cite"
)

const (
	styleInstallTitle  = `安装样式`
	styleInvalidText   = `"%s" 不是有效的样式文件。`
	styleInstalledText = `样式"%s"已成功安装。`
	styleSourceText    = `%s 在%s中引用了无效的或不存在的CSL文件作为它的代码。`
	styleInstallText   = `要从%s安装样式"%s"吗？`
	styleUpdateText    = `要从 %s用"%s"更新现有的样式 "%s"吗？`
)

type styleInstallPlan struct {
	style    *cite.Style
	path     string
	existing *cite.Style
}

type styleInstallAsk struct {
	open bool
	msg  string
	plan *styleInstallPlan
}

func (a *App) planStyleInstall(path string) (*styleInstallPlan, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	style, err := cite.ParseStyle(string(raw))
	if err != nil {
		return nil, fmt.Errorf(styleInvalidText, path)
	}
	if !style.IsDependent() && (style.Class == "" || style.Version == "") {
		return nil, fmt.Errorf(styleInvalidText, path)
	}
	ctx := context.Background()
	if style.IsDependent() {
		if _, err := a.st.Get(ctx, style.Parent); err != nil {
			return nil, fmt.Errorf(styleSourceText, style.Title, path)
		}
	}
	return &styleInstallPlan{style: style, path: path, existing: a.existingStyle(ctx, style, path)}, nil
}

func (a *App) existingStyle(ctx context.Context, style *cite.Style, path string) *cite.Style {
	if found, err := a.st.Get(ctx, style.ID); err == nil {
		return found
	}
	list, err := a.st.List(ctx)
	if err != nil {
		return nil
	}
	name := filepath.Base(path)
	for _, s := range list {
		if s.FileName != "" && strings.EqualFold(s.FileName, name) {
			return s
		}
	}
	for _, s := range list {
		if s.Title == style.Title {
			return s
		}
	}
	return nil
}

func (a *App) applyStyleInstall(ctx context.Context, plan *styleInstallPlan) error {
	style := plan.style
	style.FileName = filepath.Base(plan.path)
	if plan.existing != nil && plan.existing.ID != style.ID {
		if err := a.st.Delete(ctx, plan.existing.ID); err != nil {
			return err
		}
		if a.citeSvc != nil {
			a.citeSvc.Invalidate(plan.existing.ID)
		}
	}
	if err := a.st.Put(ctx, style); err != nil {
		return err
	}
	if a.citeSvc != nil {
		a.citeSvc.Invalidate(style.ID)
	}
	a.loadStyles()
	return nil
}

func (a *App) installStyleFile(path string) error {
	plan, err := a.planStyleInstall(path)
	if err != nil {
		return err
	}
	if err := a.applyStyleInstall(context.Background(), plan); err != nil {
		return err
	}
	a.setSig().styleMsg.Set(fmt.Sprintf(styleInstalledText, plan.style.Title))
	return nil
}

func (a *App) installStyleFromPath(path string) error {
	plan, err := a.planStyleInstall(path)
	if err != nil {
		return err
	}
	msg := fmt.Sprintf(styleInstallText, path, plan.style.Title)
	if plan.existing != nil {
		msg = fmt.Sprintf(styleUpdateText, path, plan.style.Title, plan.existing.Title)
	}
	a.syncUI(func() {
		a.mu.Lock()
		a.styleAsk = styleInstallAsk{open: true, msg: msg, plan: plan}
		a.mu.Unlock()
		bumpRev(a.setSig().styles)
	})
	return nil
}

func (a *App) styleInstallDialog() {
	rev := a.setSig().styles
	pending := func() styleInstallAsk {
		a.mu.Lock()
		defer a.mu.Unlock()
		return a.styleAsk
	}
	open := ui.NewSignal(pending().open)
	ui.Watch(rev.Get, func(int, int) { open.Set(pending().open) })
	ui.Watch(open.Get, func(now, was bool) {
		if was && !now {
			a.mu.Lock()
			a.styleAsk = styleInstallAsk{}
			a.mu.Unlock()
		}
	})
	var plan *styleInstallPlan
	marginAlertWith(open, func() string { return styleInstallTitle }, func() string {
		ask := pending()
		if ask.open {
			plan = ask.plan
		}
		return ask.msg
	},
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{Label: "安装", OnClick: func() {
			a.confirmStyleInstall(plan)
		}},
	)
}

func (a *App) confirmStyleInstall(plan *styleInstallPlan) {
	if plan == nil {
		return
	}
	if err := a.applyStyleInstall(context.Background(), plan); err != nil {
		a.setStatus(err.Error())
		return
	}
	a.setStatus(fmt.Sprintf(styleInstalledText, plan.style.Title))
}

func (a *App) settingsStyleDialogs() {
	ask := a.setSig().delAsk
	marginAlertWith(ask, func() string { return "删除样式" }, func() string {
		title := ""
		if ask.Peek() {
			if style, err := a.st.Get(context.Background(), a.set.delStyle); err == nil {
				title = style.Title
			}
		}
		return fmt.Sprintf(`您确定要删除样式"%s"吗？`, title)
	},
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{Label: "删除", OnClick: func() {
			if err := a.deleteStyle(a.set.delStyle); err != nil {
				a.setSig().styleMsg.Set(err.Error())
			}
			a.set.delStyle = ""
		}},
	)
}
