//go:build mygo_v0_pending

package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/aichat"
	"gotero/internal/aiicons"
)

var aiFetchFavicon = aiicons.FaviconFor

func (a *App) useAIIconDir() {
	if a.dir != "" {
		aiicons.SetDir(filepath.Join(a.dir, "ai-icons"))
	}
}

func aiIconErr(err error, base string) string {
	switch {
	case errors.Is(err, aiicons.ErrNoBase):
		return tr("先填接口地址，再从网站抓图标")
	case errors.Is(err, aiicons.ErrLocal):
		return tr("本机或局域网的服务抓不到图标，上传一张吧")
	case errors.Is(err, aiicons.ErrTooBig):
		return tr("图片超过 1 MB，换张小点的")
	case errors.Is(err, aiicons.ErrNotImage), errors.Is(err, aiicons.ErrEmpty):
		return tr("这张图显示不了，换成 PNG、JPG、GIF、WebP、ICO 或 SVG")
	case errors.Is(err, aiicons.ErrNotFound):
		return fmt.Sprintf(tr("在 %s 上没找到图标，上传一张吧"), aiSvcHost(base))
	}
	return tr("图标没存上：") + err.Error()
}

func (a *App) aiFormMatches(id string, adding bool) bool {
	s := &a.aiSet
	if adding {
		return s.adding
	}
	return !s.adding && s.open == id && s.form.id == id
}

func (a *App) aiFetchIcon(adding bool) {
	f := &a.aiSet.form
	a.useAIIconDir()
	f.iconBusy, f.iconMsg = true, ""
	id, base := f.id, f.base
	go func() {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		icon, err := aiFetchFavicon(ctx, base)
		a.onUI(func() {
			if !a.aiFormMatches(id, adding) {
				return
			}
			f := &a.aiSet.form
			f.iconBusy = false
			if err != nil {
				f.iconMsg = aiIconErr(err, base)
			} else {
				f.icon = icon
			}
			a.invalidate()
		})
	}()
}

func (a *App) aiUploadIcon() {
	f := &a.aiSet.form
	paths, err := a.openDialog(mygo.OpenDialogOptions{
		Title:   tr("选一张图标"),
		Filters: []mygo.FileFilter{{Name: tr("图片"), Extensions: []string{"png", "jpg", "jpeg", "gif", "webp", "ico", "svg"}}},
	})
	if err != nil || len(paths) == 0 {
		return
	}
	a.useAIIconDir()
	icon, err := aiicons.StoreFile(paths[0])
	if err != nil {
		f.iconMsg = aiIconErr(err, f.base)
		return
	}
	f.icon, f.iconMsg = icon, ""
}

func (a *App) aiIconField(c *ui.Context, k string, f *aiSvcForm, adding bool) {
	t := c.Theme()
	hint := f.iconMsg
	if hint == "" {
		if f.icon != "" {
			hint = tr("用的是你选的图标")
		} else {
			hint = tr("默认按接口地址和模型认厂商；认不出就从网站抓一个，抓不到再上传")
		}
	}
	aiFormField(c, tr("图标"), func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			cur := f.provider(aichat.Provider{ID: f.id})
			ui.Row(c).Size(30, 30).Radius(7).Border(1, t.Border).Background(t.Surface).AlignItems(ui.Center).Justify(ui.Center).Shrink(0).Children(func() {
				if !aiicons.Show(c, aiGroupIcon(cur), 18) {
					ui.Box(c).Size(18, 18)
				}
			})
			label := tr("从网站抓")
			if f.iconBusy {
				label = tr("正在找…")
			}
			if ui.Button(c.Key(k+"icon.site"), label).Disabled(f.iconBusy || strings.TrimSpace(f.base) == "").Clicked() {
				a.aiFetchIcon(adding)
			}
			if ui.Button(c.Key(k+"icon.file"), tr("上传图片…")).Disabled(f.iconBusy).Clicked() {
				a.aiUploadIcon()
			}
			if f.icon != "" && ui.Button(c.Key(k+"icon.reset"), tr("用默认")).Clicked() {
				f.icon, f.iconMsg = "", ""
			}
		})
	}, hint)
}
