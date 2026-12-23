package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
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
	st := a.aiState()
	if adding {
		return st.adding.Peek()
	}
	return !st.adding.Peek() && st.open.Peek() == id && st.form.id == id
}

func (a *App) aiFetchIcon(adding bool) {
	f := &a.aiState().form
	a.useAIIconDir()
	f.iconBusy.Set(true)
	f.iconMsg.Set("")
	id, base := f.id, f.base.Peek()
	go func() {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		icon, err := aiFetchFavicon(ctx, base)
		a.onUI(func() {
			if !a.aiFormMatches(id, adding) {
				return
			}
			f := &a.aiState().form
			f.iconBusy.Set(false)
			if err != nil {
				f.iconMsg.Set(aiIconErr(err, base))
			} else {
				f.icon.Set(icon)
				if !adding {
					a.aiSaveFormIfChanged()
				}
			}
		})
	}()
}

func (a *App) aiUploadIcon() {
	st := a.aiState()
	f := &st.form
	opts := mygo.OpenDialogOptions{
		Title:   tr("选一张图标"),
		Filters: []mygo.FileFilter{{Name: tr("图片"), Extensions: []string{"png", "jpg", "jpeg", "gif", "webp", "ico", "svg"}}},
	}
	var (
		paths []string
		err   error
	)
	if a.imp.openDlg != nil {
		paths, err = a.imp.openDlg(opts)
	} else {
		paths, err = a.openDialog(opts)
	}
	if err != nil || len(paths) == 0 {
		return
	}
	a.useAIIconDir()
	icon, err := aiicons.StoreFile(paths[0])
	if err != nil {
		f.iconMsg.Set(aiIconErr(err, f.base.Peek()))
		return
	}
	f.icon.Set(icon)
	f.iconMsg.Set("")
	if !st.adding.Peek() {
		a.aiSaveFormIfChanged()
	}
}

func (a *App) aiIconField(f *aiSvcForm, adding bool) {
	hint := func() string {
		if msg := f.iconMsg.Get(); msg != "" {
			return msg
		}
		if f.icon.Get() != "" {
			return tr("用的是你选的图标")
		}
		return tr("默认按接口地址和模型认厂商；认不出就从网站抓一个，抓不到再上传")
	}
	aiFormField(tr("图标"), func() {
		ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
			ui.Row().Style(
				s.Width(30), s.Height(30), s.Radius(7),
				s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Background(s.Palette.Surface),
				s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
			).Children(func() {
				ui.Dynamic(func() {
					cur := f.providerRead(aichat.Provider{ID: f.id})
					if !aiicons.Show(aiGroupIcon(cur), 18) {
						ui.Box().Style(s.Width(18), s.Height(18))
					}
				})
			})
			ui.Button(func() string {
				if f.iconBusy.Get() {
					return tr("正在找…")
				}
				return tr("从网站抓")
			}).Disabled(func() bool {
				return f.iconBusy.Get() || strings.TrimSpace(f.base.Get()) == ""
			}).OnClick(func() {
				a.aiFetchIcon(adding)
			})
			ui.Button(tr("上传图片…")).Disabled(f.iconBusy).OnClick(func() {
				a.aiUploadIcon()
			})
			ui.Show(func() bool { return f.icon.Get() != "" }, func() {
				ui.Button(tr("用默认")).OnClick(func() {
					f.icon.Set("")
					f.iconMsg.Set("")
					if !adding {
						a.aiSaveFormIfChanged()
					}
				})
			})
		})
	}, hint)
}
