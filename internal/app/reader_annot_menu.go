package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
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
	m.Submenu("颜色", func(sm *ui.Menu) {
		list := r.annotColors()
		cur := annotColorHexOf(list, a.Color)
		for _, col := range list {
			if annotColorMenuItem(sm, list, col.Value, col.Name).Radio(single && cur == col.Value).Chosen() {
				r.recolorAnnots(keys, col.Value)
			}
		}
		annotColorEditItem(sm, true, r.opts.EditColors)
	})
}

func (r *nativeReader) annotCardMenu(m *ui.Menu, a nreader.Annotation) {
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
	if single && m.Item("复制").Shortcut(ui.Cmd, ui.KeyC).Disabled(annotCopyText(a) == "").Chosen() {
		r.annotMenu.clipText = annotCopyText(a)
	}
	if r.opts.Notes != nil && len(addable) > 0 {
		if m.Item("添加至笔记").Chosen() {
			r.addToNote(annotKeys(addable)...)
		}
	}
	m.Separator()
	r.annotCardColorMenu(m, a, targets)
	if single {
		switch a.Type {
		case nreader.TypeUnderline:
			if m.Item("转换为高亮").Disabled(locked).Chosen() {
				r.convertAnnotation(a.Key, nreader.TypeHighlight)
			}
		case nreader.TypeHighlight:
			if m.Item("转换为下划线").Disabled(locked).Chosen() {
				r.convertAnnotation(a.Key, nreader.TypeUnderline)
			}
		}
	}
	if single && (a.Type == nreader.TypeHighlight || a.Type == nreader.TypeUnderline) {
		if m.Item("编辑批注文本").Disabled(locked).Chosen() {
			r.beginAnnotTextEdit(a.Key)
		}
	}
	if m.Item("编辑页码…").Disabled(locked).Chosen() {
		r.beginPageLabelEdit(a.Key)
	}
	if single && a.Type == nreader.TypeImage {
		if m.Item("复制图片").Chosen() {
			r.annotMenu.copyImage = a.Key
		}
		if m.Item("图片另存为…").Chosen() {
			r.annotMenu.saveImage = a.Key
		}
	}
	canMerge := r.canMergeKeys(r.annotSel.keys)
	g, hasGroup := r.groupFor(a.Key)
	canSplit := hasGroup && g.merged
	if canMerge || canSplit {
		m.Separator()
		if canMerge && m.Item("合并选中的批注").Chosen() {
			r.mergeSelected()
		}
		if canSplit && m.Item("拆开这条合并的批注").Disabled(r.opts.ReadOnly).Chosen() {
			r.splitGroup(a.Key)
		}
	}
	m.Separator()
	if m.Item("删除").Shortcut(0, ui.KeyBackspace).Disabled(locked).Danger().Chosen() {
		keys := annotKeys(writable)
		if len(keys) > 1 {
			r.annotMenu.delKeys, r.annotMenu.delAsk = keys, true
			return
		}
		r.deleteAnnots(keys)
	}
}

func (r *nativeReader) beginAnnotTextEdit(key string) bool {
	a, ok := r.annotationByKey(key)
	if !ok || a.External || r.opts.ReadOnly || r.opts.Store == nil {
		return false
	}
	if a.Type != nreader.TypeHighlight && a.Type != nreader.TypeUnderline {
		return false
	}
	r.active = a.Key
	r.annotMenu.textKey = a.Key
	r.annotMenu.textDraft = a.Text
	r.annotMenu.textFocus = true
	r.annotMenu.textShown = false
	return true
}

func (r *nativeReader) finishAnnotTextEdit() {
	key := r.annotMenu.textKey
	if key == "" {
		return
	}
	draft := r.annotMenu.textDraft
	r.annotMenu.textKey, r.annotMenu.textDraft = "", ""
	r.annotMenu.textFocus, r.annotMenu.textShown = false, false
	if strings.TrimSpace(draft) == "" {
		return
	}
	r.setAnnotText(key, draft)
}

func (r *nativeReader) annotTextEditor(c *ui.Context) {
	t := c.Theme()
	field := ui.TextAreaBase(c.Key("annot-text-edit"), &r.annotMenu.textDraft).
		Lines(2, 8).Padding(2, 4).Radius(3).Background(t.Background).Border(1, t.Accent).
		FontSize(12).Label("批注文本编辑").Placeholder("批注文本")
	if r.annotMenu.textFocus {
		r.annotMenu.textFocus = false
		field.Focus()
	}
	if field.Focused() {
		r.annotMenu.textShown = true
	} else if r.annotMenu.textShown {
		r.finishAnnotTextEdit()
		return
	}
	field.OnTextKey(func(k ui.TextKey) bool {
		if k.Key == ui.KeyEscape {
			r.finishAnnotTextEdit()
			return true
		}
		return false
	})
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
		r.annots[i].DateModified = isoNow()
		if r.opts.Store != nil {
			if err := r.opts.Store.SaveAnnotation(context.Background(), r.toReader(r.annots[i])); err != nil {
				r.status = "保存失败: " + err.Error()
				return
			}
		}
		r.invalidatePage(r.annots[i].Page)
		r.status = "批注文本已更新"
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
		r.annots[i].DateModified = isoNow()
		if r.opts.Store != nil {
			if err := r.opts.Store.SaveAnnotation(context.Background(), r.toReader(r.annots[i])); err != nil {
				r.status = "保存失败: " + err.Error()
				return
			}
		}
		r.invalidatePage(r.annots[i].Page)
		r.status = "已转换为" + kindName(kind)
		return
	}
}

func (r *nativeReader) annotImageData(key string) ([]byte, bool) {
	a, ok := r.annotationByKey(key)
	if !ok || len(a.Rects) == 0 {
		r.status = "这张图片批注没有图像区域"
		return nil, false
	}
	data, err := r.thumbData(key, a.Page, a.Rects[0])
	if err != nil || len(data) == 0 {
		r.status = "读取图片失败"
		return nil, false
	}
	return data, true
}

func (r *nativeReader) copyAnnotImage(c *ui.Context, key string) {
	data, ok := r.annotImageData(key)
	if !ok {
		return
	}
	c.Services().WriteClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, data))))
	r.status = fmt.Sprintf("已复制图片 %d KB", len(data)/1024)
}

func (r *nativeReader) saveAnnotImage(key string) {
	data, ok := r.annotImageData(key)
	if !ok {
		return
	}
	app := r.opts.App
	if app == nil {
		r.status = "没有可用的保存对话框"
		return
	}
	app.bg(func() {
		path, err := app.saveDialog(mygo.SaveDialogOptions{
			Title:       "图片另存为…",
			DefaultPath: "图片.png",
			Filters:     []mygo.FileFilter{{Name: "PNG", Extensions: []string{"png"}}},
		})
		if err != nil {
			app.onUI(func() { r.status = err.Error() })
			return
		}
		if path == "" {
			return
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			app.onUI(func() { r.status = "保存出错：" + err.Error() })
			return
		}
		app.onUI(func() { r.status = "已保存图片到 " + filepath.Base(path) })
	})
}

func (r *nativeReader) applyAnnotMenu(c *ui.Context) {
	if text := r.annotMenu.clipText; text != "" {
		r.annotMenu.clipText = ""
		c.WriteClipboard(text)
		r.status = fmt.Sprintf("已复制 %d 字", len([]rune(text)))
	}
	if key := r.annotMenu.copyImage; key != "" {
		r.annotMenu.copyImage = ""
		r.copyAnnotImage(c, key)
	}
	if key := r.annotMenu.saveImage; key != "" {
		r.annotMenu.saveImage = ""
		r.saveAnnotImage(key)
	}
}
