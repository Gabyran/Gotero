package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
)

type annotMenuState struct {
	textKey   string
	textDraft string
	textFocus bool
	textShown bool
	clipText  string
	copyImage string
	saveImage string
	delKeys   []string
	delAsk    bool
}

func annotCopyText(a nreader.Annotation) string {
	if a.Text != "" {
		return a.Text
	}
	return a.Comment
}

func (r *nativeReader) annotCardColorMenu(m *ui.Menu, a nreader.Annotation, targets []nreader.Annotation) {
	writable := r.annotWritable(targets)
	if len(writable) == 0 {
		return
	}
	keys := annotKeys(writable)
	single := len(targets) == 1
	m.Submenu(tr("颜色"), func(sm *ui.Menu) {
		list := r.annotColors()
		cur := annotColorHexOf(list, a.Color)
		for _, col := range list {
			col := col
			annotColorMenuItem(sm, list, col.Value, col.Name).Radio(single && cur == col.Value).OnClick(func() {
				r.recolorAnnots(keys, col.Value)
				r.wp3bBump()
			})
		}
		annotColorEditItem(sm, true, r.opts.EditColors)
	})
}

func (r *nativeReader) annotCardMenu(m *ui.Menu, a nreader.Annotation) {
	c := ui.Current()
	targets := r.annotMenuTargets(a.Key)
	writable := r.annotWritable(targets)
	locked := len(writable) == 0
	single := len(targets) == 1
	addable := make([]nreader.Annotation, 0, len(targets))
	for _, t := range targets {
		if !t.External {
			addable = append(addable, t)
		}
	}
	if single {
		cp := annotCopyText(a)
		m.Item(tr("复制")).Shortcut(ui.Cmd, ui.KeyC).Disabled(cp == "").OnClick(func() {
			c.Clipboard().SetText(cp)
			r.status = trf("已复制 %d 字", len([]rune(cp)))
			r.wp3bBump()
		})
	}
	if r.opts.Notes != nil && len(addable) > 0 {
		keys := annotKeys(addable)
		m.Item(tr("添加至笔记")).OnClick(func() {
			r.addToNote(keys...)
			r.wp3bBump()
		})
	}
	m.Separator()
	r.annotCardColorMenu(m, a, targets)
	if single {
		switch a.Type {
		case nreader.TypeUnderline:
			m.Item(tr("转换为高亮")).Disabled(locked).OnClick(func() {
				r.convertAnnotation(a.Key, nreader.TypeHighlight)
			})
		case nreader.TypeHighlight:
			m.Item(tr("转换为下划线")).Disabled(locked).OnClick(func() {
				r.convertAnnotation(a.Key, nreader.TypeUnderline)
			})
		}
	}
	if single && (a.Type == nreader.TypeHighlight || a.Type == nreader.TypeUnderline) {
		m.Item(tr("编辑批注文本")).Disabled(locked).OnClick(func() {
			r.beginAnnotTextEdit(a.Key)
		})
	}
	m.Item(tr("编辑页码…")).Disabled(locked).OnClick(func() {
		r.beginPageLabelEdit(a.Key)
		r.wp3bBump()
	})
	if single && a.Type == nreader.TypeImage {
		m.Item(tr("复制图片")).OnClick(func() {
			r.copyAnnotImage(c, a.Key)
			r.wp3bBump()
		})
		m.Item(tr("图片另存为…")).OnClick(func() {
			r.saveAnnotImage(a.Key)
		})
	}
	canMerge := r.canMergeKeys(r.annotSel.keys)
	g, hasGroup := r.groupFor(a.Key)
	canSplit := hasGroup && g.merged
	if canMerge || canSplit {
		m.Separator()
		if canMerge {
			m.Item(tr("合并选中的批注")).OnClick(func() {
				r.mergeSelected()
			})
		}
		if canSplit {
			m.Item(tr("拆开这条合并的批注")).Disabled(r.opts.ReadOnly).OnClick(func() {
				r.splitGroup(a.Key)
			})
		}
	}
	m.Separator()
	m.Item(tr("删除")).Shortcut(0, ui.KeyBackspace).Disabled(locked).Danger().OnClick(func() {
		keys := annotKeys(writable)
		if len(keys) > 1 {
			r.annotMenu.delKeys = keys
			r.annotMenu.delAsk = true
			r.wp3bSigs().delAsk.Set(true)
			r.wp3bBump()
			return
		}
		r.deleteAnnots(keys)
	})
}

func (r *nativeReader) beginAnnotTextEdit(key string) bool {
	a, ok := r.annotationByKey(key)
	if !ok || a.External || r.opts.ReadOnly || r.opts.Store == nil {
		return false
	}
	if a.Type != nreader.TypeHighlight && a.Type != nreader.TypeUnderline {
		return false
	}
	r.focusAnnot(a.Key)
	r.annotMenu.textKey = a.Key
	r.annotMenu.textDraft = a.Text
	r.annotMenu.textFocus = true
	r.annotMenu.textShown = false
	if !r.cardShown(a.Key) {
		r.openAnnotPopup(a.Key)
	}
	sg := r.wp3bSigs()
	sg.annotTextDraft.Set(a.Text)
	r.wp3bBump()
	return true
}

func (r *nativeReader) finishAnnotTextEdit() {
	key := r.annotMenu.textKey
	if key == "" {
		return
	}
	sg := r.wp3bSigs()
	draft := r.annotMenu.textDraft
	if sgDraft := sg.annotTextDraft.Peek(); sgDraft != draft && draft == "" {
		draft = sgDraft
	}
	r.annotMenu.textKey, r.annotMenu.textDraft = "", ""
	r.annotMenu.textFocus, r.annotMenu.textShown = false, false
	sg.annotTextDraft.Set("")
	if strings.TrimSpace(draft) == "" {
		r.wp3bBump()
		return
	}
	r.setAnnotText(key, draft)
	r.wp3bBump()
}

func (r *nativeReader) annotTextEditor() {
	draftSig := ui.NewSignal(r.annotMenu.textDraft)
	field := ui.TextAreaBase(draftSig).
		Lines(2, 8).
		Placeholder(tr("批注文本")).
		OnChange(func() {
			r.annotMenu.textDraft = draftSig.Peek()
		}).
		OnTextKey(func(k ui.TextKey) bool {
			if k.Key == ui.KeyEscape {
				r.finishAnnotTextEdit()
				return true
			}
			return false
		})
	if r.annotMenu.textFocus {
		r.annotMenu.textFocus = false
		field.AutoFocus()
	}
	if r.opts.App != nil {
		r.opts.App.trackReaderTextInput(field.Element)
	}
	field.Key("annot-text-edit").
		Label(tr("批注文本编辑")).
		OnFocus(func(in bool) {
			if in {
				r.annotMenu.textShown = true
			} else if r.annotMenu.textShown {
				r.finishAnnotTextEdit()
			}
		}).
		Style(
			s.Padding(spaceHair, spaceTight), s.Radius(3),
			s.Background(s.Palette.Background),
			s.BorderWidth(1), s.BorderColor(s.Palette.Accent),
			s.FontSize(12),
		)
}

func (r *nativeReader) setAnnotText(key, text string) {
	for i := range r.annots {
		if r.annots[i].Key != key {
			continue
		}
		if r.annots[i].Text == text {
			return
		}
		r.annots[i].Text = text
		r.annots[i].DateModified = wp3bIsoNow()
		if r.opts.Store != nil {
			if err := r.opts.Store.SaveAnnotation(context.Background(), r.toReader(r.annots[i])); err != nil {
				r.status = trf("保存失败: %s", err.Error())
				r.wp3bBump()
				return
			}
		}
		r.status = tr("批注文本已更新")
		r.wp3bBump()
		return
	}
}

func (r *nativeReader) convertAnnotation(key, kind string) {
	for i := range r.annots {
		if r.annots[i].Key != key {
			continue
		}
		if r.annots[i].Type == kind {
			return
		}
		if r.annots[i].External || r.opts.ReadOnly {
			return
		}
		r.annots[i].Type = kind
		r.annots[i].DateModified = wp3bIsoNow()
		if r.opts.Store != nil {
			if err := r.opts.Store.SaveAnnotation(context.Background(), r.toReader(r.annots[i])); err != nil {
				r.status = trf("保存失败: %s", err.Error())
				r.wp3bBump()
				return
			}
		}
		r.invalidatePage(r.annots[i].Page)
		r.status = trf("已转换为%s", tr(kindName(kind)))
		r.wp3bBump()
		return
	}
}

func (r *nativeReader) annotImageData(key string) ([]byte, bool) {
	a, ok := r.annotationByKey(key)
	if !ok || len(a.Rects) == 0 {
		r.status = tr("这张图片批注没有图像区域")
		return nil, false
	}
	data, err := r.thumbData(key, a.Page, a.Rects[0])
	if err != nil || len(data) == 0 {
		r.status = tr("读取图片失败")
		return nil, false
	}
	return data, true
}

func (r *nativeReader) copyAnnotImage(c *ui.Context, key string) {
	data, ok := r.annotImageData(key)
	if !ok {
		return
	}
	c.Clipboard().SetData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, data))))
	r.status = trf("已复制图片 %d KB", len(data)/1024)
}

func (r *nativeReader) saveAnnotImage(key string) {
	data, ok := r.annotImageData(key)
	if !ok {
		return
	}
	app := r.opts.App
	if app == nil {
		r.status = tr("没有可用的保存对话框")
		return
	}
	app.bg(func() {
		path, err := app.saveDialog(mygo.SaveDialogOptions{
			Title:       tr("图片另存为…"),
			DefaultPath: tr("图片.png"),
			Filters:     []mygo.FileFilter{{Name: "PNG", Extensions: []string{"png"}}},
		})
		if err != nil {
			app.onUI(func() {
				r.status = err.Error()
				r.wp3bBump()
			})
			return
		}
		if path == "" {
			return
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			app.onUI(func() {
				r.status = trf("保存出错：%s", err.Error())
				r.wp3bBump()
			})
			return
		}
		app.onUI(func() {
			r.status = trf("已保存图片到 %s", filepath.Base(path))
			r.wp3bBump()
		})
	})
}

func (r *nativeReader) applyAnnotMenu() {
	if r.annotMenu.clipText == "" && r.annotMenu.copyImage == "" && r.annotMenu.saveImage == "" {
		return
	}
	c := ui.Current()
	if text := r.annotMenu.clipText; text != "" {
		r.annotMenu.clipText = ""
		c.Clipboard().SetText(text)
		r.status = trf("已复制 %d 字", len([]rune(text)))
		r.wp3bBump()
	}
	if key := r.annotMenu.copyImage; key != "" {
		r.annotMenu.copyImage = ""
		r.copyAnnotImage(c, key)
		r.wp3bBump()
	}
	if key := r.annotMenu.saveImage; key != "" {
		r.annotMenu.saveImage = ""
		r.saveAnnotImage(key)
	}
}
