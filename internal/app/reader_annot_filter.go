//go:build mygo_v0_pending

package app

import (
	"slices"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/nreader"
)

func (r *nativeReader) filterColors() []string {
	colors := make([]string, 0, len(r.annots))
	for _, a := range r.annots {
		colors = append(colors, a.Color)
	}
	return annotColorsInAnnots(r.annotColors(), colors)
}

func (r *nativeReader) filterTags() []string {
	var out []string
	for _, a := range r.annots {
		for _, tag := range a.Tags {
			if !slices.Contains(out, tag) {
				out = append(out, tag)
			}
		}
	}
	sort.Strings(out)
	return out
}

func (r *nativeReader) annotFilterCriteriaActive() bool {
	return len(r.annotSelColors) > 0 || len(r.annotSelTags) > 0 || len(r.annotSelAuthors) > 0
}

func (r *nativeReader) annotFiltering() bool {
	return r.annotFilterCriteriaActive() || strings.TrimSpace(r.annotQ) != ""
}

func (r *nativeReader) annotMatches(a nreader.Annotation) bool {
	if !annotColorMatches(r.annotSelColors, r.annotColors(), a.Color) {
		return false
	}
	if len(r.annotSelTags) > 0 && !slices.ContainsFunc(a.Tags, func(tag string) bool {
		return slices.Contains(r.annotSelTags, tag)
	}) {
		return false
	}
	if !r.annotByAuthor(a) {
		return false
	}
	q := strings.ToLower(strings.TrimSpace(r.annotQ))
	if q == "" {
		return true
	}
	return strings.Contains(strings.ToLower(a.Text+" "+a.Comment+" "+strings.Join(a.Tags, " ")), q)
}

func (r *nativeReader) toggleAnnotColor(col string) {
	if i := slices.Index(r.annotSelColors, col); i >= 0 {
		r.annotSelColors = slices.Delete(r.annotSelColors, i, i+1)
		return
	}
	r.annotSelColors = append(r.annotSelColors, col)
}

func (r *nativeReader) toggleAnnotTag(tag string) {
	if i := slices.Index(r.annotSelTags, tag); i >= 0 {
		r.annotSelTags = slices.Delete(r.annotSelTags, i, i+1)
		return
	}
	r.annotSelTags = append(r.annotSelTags, tag)
}

func (r *nativeReader) clearAnnotFilters() {
	r.annotSelColors = nil
	r.annotSelTags = nil
	r.annotSelAuthors = nil
	r.annotQ = ""
}

func (r *nativeReader) annotFilterBar(c *ui.Context) {
	colors, tags, authors := r.filterColors(), r.filterTags(), r.filterAuthors()
	hasCriteria := len(colors) > 1 || len(tags) > 1 || len(authors) > 1
	t := c.Theme()
	ui.Column(c).Padding(6, 10, 8, 10).Gap(6).Background(marginColor(t)).Children(func() {
		if !hasCriteria {
			ui.Text(c, tr("没有可筛选的颜色、标签或作者")).FontSize(11).TextColor(t.TextMuted)
			return
		}
		if len(colors) > 1 {
			ui.Row(c).Wrap().Gap(5).AlignItems(ui.Center).Children(func() {
				list := r.annotColors()
				for _, col := range colors {
					chip := annotColorFilterChip(c, list, col, slices.Contains(r.annotSelColors, col))
					if chip.Clicked() {
						r.toggleAnnotColor(col)
					}
				}
			})
		}
		if len(tags) > 1 {
			ui.Row(c).Wrap().Gap(4).AlignItems(ui.Center).Children(func() {
				for _, tag := range tags {
					on := slices.Contains(r.annotSelTags, tag)
					chip := ui.ButtonBase(c.Key("filter-tag-"+tag)).Padding(1, 6).Radius(9).
						Label(tr("筛选标签 ") + tag).Tooltip(tr("按标签筛选"))
					switch {
					case on:
						chip.Background(t.Accent)
					case chip.Hovered():
						chip.Background(t.SurfaceHover)
					}
					chip.Children(func() {
						color := t.TextMuted
						if on {
							color = t.AccentText
						}
						ui.Text(c, tag).FontSize(11).TextColor(color).SingleLine()
					})
					if chip.Clicked() {
						r.toggleAnnotTag(tag)
					}
				}
			})
		}
		if len(authors) > 1 {
			ui.Row(c).Wrap().Gap(4).AlignItems(ui.Center).Children(func() {
				for _, author := range authors {
					on := slices.Contains(r.annotSelAuthors, author)
					chip := ui.ButtonBase(c.Key("filter-author-"+author)).Padding(1, 6).Gap(3).Radius(9).
						Label(tr("筛选作者 ") + author).Tooltip(tr("按作者筛选"))
					switch {
					case on:
						chip.Background(t.Accent)
					case chip.Hovered():
						chip.Background(t.SurfaceHover)
					}
					chip.Children(func() {
						color := t.TextMuted
						if on {
							color = t.AccentText
						}
						ui.Icon(c, icons.Get("user-round")).FontSize(10).TextColor(color)
						ui.Text(c, author).FontSize(11).TextColor(color).SingleLine()
					})
					if chip.Clicked() {
						r.toggleAnnotAuthor(author)
					}
				}
			})
		}
		if r.annotFiltering() {
			ui.Row(c).AlignItems(ui.Center).Children(func() {
				ui.Spacer(c)
				if ui.Button(c.Key("annot-clear"), tr("清除")).Clicked() {
					r.clearAnnotFilters()
				}
			})
		}
	})
}
