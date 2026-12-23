package app

import (
	"context"
	"regexp"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/recognize"
	"gotero/internal/translate"
)

type lookupSignals struct {
	open     *ui.Signal[bool]
	text     *ui.Signal[string]
	busy     *ui.Signal[bool]
	msgTitle *ui.Signal[string]
	msg      *ui.Signal[string]
}

type lookupState struct {
	open     bool
	text     string
	busy     bool
	msgTitle string
	msg      string
	sigs     *lookupSignals
}

func (d *lookupState) sig() *lookupSignals {
	if d.sigs == nil {
		d.sigs = &lookupSignals{
			open:     ui.NewSignal(d.open),
			text:     ui.NewSignal(d.text),
			busy:     ui.NewSignal(d.busy),
			msgTitle: ui.NewSignal(d.msgTitle),
			msg:      ui.NewSignal(d.msg),
		}
	}
	return d.sigs
}

func (a *App) lookupButton(_ func(string, string, s.Color) ui.Element) {
	d := &a.look
	ls := d.sig()
	ui.Watch(ls.open.Get, func(on, _ bool) {
		d.open = on
	})
	hovered := ui.NewSignal(false)
	b := ui.ButtonBase().Key("toolbar-lookup").
		Style(
			s.Height(28), s.Padding(0, spaceGroup), s.Gap(spaceTight), s.Radius(6),
			s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
			s.Dynamic(func() s.Attr {
				if ls.open.Get() {
					return s.Of(s.Background(marginStyle.AccentSoft), s.TextColor(s.Palette.Accent))
				}
				return s.Of(s.Background(marginStyle.Fill), s.TextColor(s.Palette.Text),
					hoverFade(s.Background(marginStyle.FillStrong)))
			}),
		).
		Label(tr("通过标识符添加条目")).
		Tooltip(tr("输入 DOI、ISBN、arXiv ID 或 PMID 快速添加条目")).
		OnHover(hovered.Set)
	b.Children(func() {
		icons.Animated("scan-barcode", icons.AnimOptions{
			Size:    14,
			Hovered: hovered.Get,
			ColorFunc: func() s.Color {
				if ls.open.Get() {
					return s.Palette.Accent
				}
				if hovered.Get() {
					return s.Palette.Text
				}
				return s.Palette.TextMuted
			},
		})
		ui.Text(tr("DOI / 标识符")).Style(s.FontSize(12), s.SingleLine(true), s.Dynamic(func() s.Attr {
			if ls.open.Get() {
				return s.TextColor(s.Palette.Accent)
			}
			return s.TextColor(s.Palette.Text)
		}))
	})
	b.OnClick(func() {
		next := !ls.open.Peek()
		if next {
			d.msgTitle, d.msg = "", ""
			ls.msgTitle.Set("")
			ls.msg.Set("")
		}
		d.open = next
		ls.open.Set(next)
	})
	marginPopover(b, ls.open, a.lookupPanel)
}

func (a *App) lookupPanel() {
	d := &a.look
	ls := d.sig()
	ui.Column().Style(s.Width(420), s.Padding(spaceGroup), s.Gap(spacePair)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
			ui.Icon(icons.Get("scan-barcode")).Style(s.FontSize(14), s.TextColor(s.Palette.Accent), s.NoShrink(true))
			ui.Text(tr("通过标识符添加条目")).Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text), s.SingleLine(true))
			ui.Spacer()
			ui.Text(tr("支持批量换行粘贴")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.NoShrink(true))
		})
		ui.TextArea(ls.text).Lines(2, 5).
			Placeholder(tr("例如：10.1038/s41586-024-07415-y 或 2303.08774")).
			OnChange(func() { d.text = ls.text.Peek() }).
			OnTextKey(func(k ui.TextKey) bool {
				if k.Key == ui.KeyEnter && k.Mods == 0 {
					a.addByIdentifiers()
					return true
				}
				return false
			}).
			AutoFocus().Label(tr("标识符")).Disabled(ls.busy)
		ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
			ui.Show(ls.busy, func() {
				ui.ProgressBar(-1).Style(s.Grow(1)).Label(tr("正在检索…"))
			}, func() {
				ui.Text(tr("支持 DOI · ISBN · arXiv ID · PMID · ADS")).
					Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.Shrink(1), s.SingleLine(true))
			})
			ui.PrimaryButton(tr("查找并添加")).
				Disabled(func() bool { return ls.busy.Get() || strings.TrimSpace(ls.text.Get()) == "" }).
				OnClick(a.addByIdentifiers)
		})
		ui.Show(func() bool { return ls.msg.Get() != "" }, func() {
			ui.Column().Style(s.Gap(spaceTight)).Children(func() {
				ui.Show(func() bool { return ls.msgTitle.Get() != "" }, func() {
					ui.Text(ls.msgTitle).Style(s.FontSize(12), s.FontWeight(s.Bold))
				})
				ui.Text(ls.msg).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.MaxLines(3))
			})
		})
	})
}

func (a *App) addByIdentifiers() {
	d := &a.look
	ls := d.sig()
	if d.busy {
		return
	}
	if ls.text.Peek() != d.text && d.text != "" && ls.text.Peek() == "" {
		ls.text.Set(d.text)
	}
	d.text = ls.text.Peek()
	ids := lookupIdentifiers(d.text)
	if len(ids) == 0 {
		d.msgTitle = tr("检索失败")
		d.msg = tr("Gotero 无法在您的输入中找到任何标识符，请验证您的输入，然后重试。")
		ls.msgTitle.Set(d.msgTitle)
		ls.msg.Set(d.msg)
		return
	}
	lib, target := a.wp2bImportDestination(context.Background())
	d.busy, d.msgTitle, d.msg = true, "", ""
	ls.busy.Set(true)
	ls.msgTitle.Set("")
	ls.msg.Set("")
	a.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		items := a.lookupIdentifierItems(ctx, ids)
		if len(items) == 0 {
			a.onUI(func() {
				d.busy = false
				d.msgTitle = tr("检索失败")
				d.msg = tr("Gotero 无法找到指定标识符的记录。请检查标识符，然后再试。")
				ls.busy.Set(false)
				ls.msgTitle.Set(d.msgTitle)
				ls.msg.Set(d.msg)
			})
			return
		}
		if _, err := a.wp2bSaveTranslatedTreeIn(ctx, lib, target, items, true); err != nil {
			a.onUI(func() {
				d.busy = false
				d.msgTitle = tr("检索失败")
				d.msg = err.Error()
				ls.busy.Set(false)
				ls.msgTitle.Set(d.msgTitle)
				ls.msg.Set(d.msg)
			})
			return
		}
		a.onUI(func() {
			d.busy, d.open, d.text = false, false, ""
			d.msgTitle, d.msg = "", ""
			ls.busy.Set(false)
			ls.open.Set(false)
			ls.text.Set("")
			ls.msgTitle.Set("")
			ls.msg.Set("")
		})
	})
}

func (a *App) wp2bImportDestination(ctx context.Context) (int, int64) {
	lib, target := a.importDestination(ctx)
	if lib != 0 {
		return lib, target
	}
	cur := a.sig().cur.Peek()
	if cur.kind == "coll" && a.st != nil {
		if clib, _, err := a.st.CollectionRef(cur.id); err == nil && clib != 0 {
			return clib, cur.id
		}
	}
	if a.st != nil {
		if libs, err := a.st.Libraries(ctx); err == nil {
			for _, l := range libs {
				if l.Type == "user" {
					return l.ID, 0
				}
			}
			if len(libs) > 0 {
				return libs[0].ID, 0
			}
		}
	}
	return 1, 0
}

func (a *App) wp2bSaveTranslatedTreeIn(ctx context.Context, lib int, target int64, items []translate.Item, forceTagType bool) (int, error) {
	n, err := a.saveTranslatedTreeIn(ctx, lib, target, items, "", nil, forceTagType)
	if n > 0 || err != nil {
		return n, err
	}
	datas, derr := toConnectorItems(items)
	if derr != nil {
		return 0, derr
	}
	saved, serr := a.st.SaveItems(ctx, lib, a.translatedTags(a.withoutAutomaticTags(datas), forceTagType))
	if serr != nil {
		return 0, serr
	}
	if target != 0 && len(saved) > 0 {
		var savedIDs []int64
		for _, it := range saved {
			if id, ierr := a.st.ItemIDByKey(lib, it.Key); ierr == nil && id != 0 {
				savedIDs = append(savedIDs, id)
			}
		}
		if len(savedIDs) > 0 {
			_, _ = a.st.AddToCollection(target, savedIDs)
		}
	}
	a.onUI(func() {
		a.wp2bRefreshLibrary(a.sig().selID.Peek())
	})
	return len(saved), nil
}

func (a *App) lookupIdentifierItems(ctx context.Context, ids []string) []translate.Item {
	tr, release, err := a.wp2bTranslator(ctx)
	if err != nil {
		a.logf("lookup: %v", err)
		return nil
	}
	defer release()
	var out []translate.Item
	for _, id := range ids {
		res, err := tr.Lookup(ctx, id)
		if err != nil {
			a.logf("lookup %s: %v", id, err)
			continue
		}
		out = append(out, res.Items...)
	}
	return out
}

var (
	lookupDashesRE  = regexp.MustCompile(`[\x{002D}\x{00AD}\x{2010}-\x{2015}\x{2212}]+`)
	lookupISBNRE    = regexp.MustCompile(`97[89][0-9]{10}|[0-9]{9}[0-9X]`)
	lookupArxivNew  = regexp.MustCompile(`[0-9]{4}\.[0-9]{4,5}`)
	lookupArxivOld  = regexp.MustCompile(`[A-Za-z.\-]+/[0-9]{7}`)
	lookupADSRE     = regexp.MustCompile(`\b[0-9]{4}\D\S{13}[A-Z.:]\b`)
	lookupDigitsRE  = regexp.MustCompile(`[0-9]+`)
	lookupTokenFunc = func(r rune) bool {
		return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\u00A0'
	}
)

func lookupIdentifiers(text string) []string {
	if ids := lookupDOIs(text); len(ids) > 0 {
		return ids
	}
	if ids := lookupISBNs(text); len(ids) > 0 {
		return ids
	}
	if ids := lookupArXivs(text); len(ids) > 0 {
		return ids
	}
	if ids := lookupADSs(text); len(ids) > 0 {
		return ids
	}
	return lookupPMIDs(text)
}

func lookupDOIs(text string) []string {
	var out []string
	for _, tok := range strings.FieldsFunc(text, lookupTokenFunc) {
		if v := recognize.DOI(tok); v != "" {
			out = append(out, v)
		}
	}
	return lookupUnique(out)
}

func lookupISBNs(text string) []string {
	base := strings.ToUpper(lookupDashesRE.ReplaceAllString(text, ""))
	candidates := []string{base, strings.ReplaceAll(strings.ReplaceAll(base, " ", ""), "\u00A0", "")}
	for _, s := range candidates {
		var out []string
		for _, m := range lookupISBNRE.FindAllStringIndex(s, -1) {
			if m[0] > 0 && isDigit(s[m[0]-1]) {
				continue
			}
			if m[1] < len(s) && isDigit(s[m[1]]) {
				continue
			}
			if v := recognize.CleanISBN(s[m[0]:m[1]]); v != "" {
				out = append(out, v)
			}
		}
		if out = lookupUnique(out); len(out) > 0 {
			return out
		}
	}
	return nil
}

func lookupArXivs(text string) []string {
	var out []string
	for _, m := range lookupArxivNew.FindAllStringIndex(text, -1) {
		if m[0] > 0 && isDigit(text[m[0]-1]) {
			continue
		}
		if m[1] < len(text) && isDigit(text[m[1]]) {
			continue
		}
		out = append(out, text[m[0]:m[1]])
	}
	if out = lookupUnique(out); len(out) > 0 {
		return out
	}
	for _, m := range lookupArxivOld.FindAllStringIndex(text, -1) {
		if m[0] > 0 && isArxivLetter(text[m[0]-1]) {
			continue
		}
		if m[1] < len(text) && isDigit(text[m[1]]) {
			continue
		}
		out = append(out, text[m[0]:m[1]])
	}
	return lookupUnique(out)
}

func lookupADSs(text string) []string {
	return lookupUnique(lookupADSRE.FindAllString(text, -1))
}

func lookupPMIDs(text string) []string {
	var out []string
	for _, m := range lookupDigitsRE.FindAllStringIndex(text, -1) {
		if m[1]-m[0] > 9 {
			continue
		}
		if m[0] > 0 && !isPMIDLead(text[m[0]-1]) {
			continue
		}
		if m[1] < len(text) && !isPMIDTail(text[m[1]]) {
			continue
		}
		out = append(out, text[m[0]:m[1]])
	}
	return lookupUnique(out)
}

func isDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

func isArxivLetter(b byte) bool {
	return b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z'
}

func isPMIDLead(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == ',' || b == ':'
}

func isPMIDTail(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == ','
}

func lookupUnique(list []string) []string {
	seen := make(map[string]bool, len(list))
	out := list[:0]
	for _, s := range list {
		if seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}
