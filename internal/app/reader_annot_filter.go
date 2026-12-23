package app

import (
	"slices"
	"sort"
	"strings"

	s "github.com/egoist/mygo/style"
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
		r.wp3bBump()
		return
	}
	r.annotSelColors = append(r.annotSelColors, col)
	r.wp3bBump()
}

func (r *nativeReader) toggleAnnotTag(tag string) {
	if i := slices.Index(r.annotSelTags, tag); i >= 0 {
		r.annotSelTags = slices.Delete(r.annotSelTags, i, i+1)
		r.wp3bBump()
		return
	}
	r.annotSelTags = append(r.annotSelTags, tag)
	r.wp3bBump()
}

func (r *nativeReader) clearAnnotFilters() {
	r.annotSelColors = nil
	r.annotSelTags = nil
	r.annotSelAuthors = nil
	r.annotQ = ""
	r.wp3bBump()
}

func (r *nativeReader) annotFilterBar() {
	sg := r.wp3bSigs()
	ui.Dynamic(func() {
		sg.rev.Get()
		colors, tags, authors := r.filterColors(), r.filterTags(), r.filterAuthors()
		hasCriteria := len(colors) > 1 || len(tags) > 1 || len(authors) > 1
		ui.Column().Style(s.Padding(spaceGroup, spacePair, spaceGroup, spacePair), s.Gap(spaceGroup), s.Background(marginStyle.Margin)).Children(func() {
			if !hasCriteria {
				ui.Text(tr("没有可筛选的颜色、标签或作者")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				return
			}
			if len(colors) > 1 {
				ui.Row().Style(s.Wrap(true), s.Gap(spaceTight), s.Align(s.Center)).Children(func() {
					list := r.annotColors()
					for _, col := range colors {
						col := col
						annotColorFilterChip(list, col, slices.Contains(r.annotSelColors, col)).OnClick(func() {
							r.toggleAnnotColor(col)
						})
					}
				})
			}
			if len(tags) > 1 {
				ui.Row().Style(s.Wrap(true), s.Gap(spaceTight), s.Align(s.Center)).Children(func() {
					for _, tag := range tags {
						tag := tag
						on := slices.Contains(r.annotSelTags, tag)
						var chipLook s.Attr
						fg := s.Palette.TextMuted
						if on {
							chipLook = s.Background(s.Palette.Accent)
							fg = s.Palette.AccentText
						} else {
							chipLook = s.Hover(s.Background(s.Palette.SurfaceHover))
						}
						ui.ButtonBase().Key("filter-tag-" + tag).
							Label(tr("筛选标签 ") + tag).
							Tooltip(tr("按标签筛选")).
							OnClick(func() { r.toggleAnnotTag(tag) }).
							Style(s.Padding(spaceHair, spaceGroup), s.Radius(9), chipLook).
							Children(func() {
								ui.Text(tag).Style(s.FontSize(11), s.TextColor(fg), s.SingleLine(true))
							})
					}
				})
			}
			if len(authors) > 1 {
				ui.Row().Style(s.Wrap(true), s.Gap(spaceTight), s.Align(s.Center)).Children(func() {
					for _, author := range authors {
						author := author
						on := slices.Contains(r.annotSelAuthors, author)
						var chipLook s.Attr
						fg := s.Palette.TextMuted
						if on {
							chipLook = s.Background(s.Palette.Accent)
							fg = s.Palette.AccentText
						} else {
							chipLook = s.Hover(s.Background(s.Palette.SurfaceHover))
						}
						ui.ButtonBase().Key("filter-author-" + author).
							Label(tr("筛选作者 ") + author).
							Tooltip(tr("按作者筛选")).
							OnClick(func() { r.toggleAnnotAuthor(author) }).
							Style(s.Padding(spaceHair, spaceGroup), s.Gap(spaceTight), s.Radius(9), chipLook).
							Children(func() {
								ui.Icon(icons.Get("user-round")).Style(s.FontSize(10), s.TextColor(fg))
								ui.Text(author).Style(s.FontSize(11), s.TextColor(fg), s.SingleLine(true))
							})
					}
				})
			}
			if r.annotFiltering() {
				ui.Row().Style(s.Align(s.Center)).Children(func() {
					ui.Spacer()
					ui.Button(tr("清除")).Key("annot-clear").OnClick(r.clearAnnotFilters)
				})
			}
		})
	})
}
