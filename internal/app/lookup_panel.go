//go:build mygo_v0_pending

package app

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/recognize"
	"gotero/internal/translate"
)

const (
	lookupDescription    = "输入 ISBN、DOI、PMID、arXiv ID 或 ADS 条码来添加条目到您的文库："
	lookupFailureTitle   = "检索失败"
	lookupNoIdentifier   = "gotero 无法在您的输入中找到任何标识符，请验证您的输入，然后重试。"
	lookupNotFound       = "gotero 无法找到指定标识符的记录。请检查标识符，然后再试。"
	lookupSearchingLabel = "正在检索…"
)

type lookupState struct {
	open     bool
	text     string
	busy     bool
	msgTitle string
	msg      string
}

func (a *App) lookupButton(c *ui.Context, tool func(string, string, ui.Color) ui.Element) {
	b := tool("search", "通过标识符添加条目", c.Theme().TextMuted)
	if b.Clicked() {
		if !a.look.open {
			a.look.msgTitle, a.look.msg = "", ""
		}
		a.look.open = !a.look.open
	}
	marginPopover(c, b, &a.look.open, func() {
		a.lookupPanel(c)
	})
}

func (a *App) lookupPanel(c *ui.Context) {
	t := c.Theme()
	d := &a.look
	ui.Column(c).Width(420).Gap(8).Children(func() {
		ui.Text(c, lookupDescription).FontSize(12).TextColor(t.TextMuted)
		field := ui.TextArea(c, &d.text).Lines(1, 5).AutoFocus().Label("标识符").Disabled(d.busy)
		field.OnTextKey(func(k ui.TextKey) bool {
			if k.Key == ui.KeyEnter && k.Mods == 0 {
				a.addByIdentifiers()
				return true
			}
			return false
		})
		if d.busy || strings.Contains(d.text, "\n") {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if d.busy {
					ui.Progress(c, -1).Grow(1).Label(lookupSearchingLabel)
				} else if ui.Button(c, "搜索").Clicked() {
					a.addByIdentifiers()
				}
			})
		}
		if d.msg != "" {
			ui.Column(c).Gap(2).Children(func() {
				if d.msgTitle != "" {
					ui.Text(c, d.msgTitle).FontSize(12).Bold()
				}
				ui.Text(c, d.msg).FontSize(12).TextColor(t.Danger).MaxLines(3)
			})
		}
	})
}

func (a *App) addByIdentifiers() {
	d := &a.look
	if d.busy {
		return
	}
	ids := lookupIdentifiers(d.text)
	if len(ids) == 0 {
		d.msgTitle, d.msg = lookupFailureTitle, lookupNoIdentifier
		return
	}
	lib, target := a.importDestination(context.Background())
	d.busy, d.msgTitle, d.msg = true, "", ""
	a.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		items := a.lookupIdentifierItems(ctx, ids)
		if len(items) == 0 {
			a.onUI(func() {
				d.busy, d.msgTitle, d.msg = false, lookupFailureTitle, lookupNotFound
			})
			return
		}
		if _, err := a.saveTranslatedTreeIn(ctx, lib, target, items, "", nil, true); err != nil {
			a.onUI(func() {
				d.busy, d.msgTitle, d.msg = false, lookupFailureTitle, err.Error()
			})
			return
		}
		a.onUI(func() {
			d.busy, d.open, d.text = false, false, ""
			d.msgTitle, d.msg = "", ""
		})
	})
}

func (a *App) lookupIdentifierItems(ctx context.Context, ids []string) []translate.Item {
	tr, release, err := a.translator(ctx)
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
