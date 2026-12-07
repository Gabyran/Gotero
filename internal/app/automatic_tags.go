//go:build mygo_v0_pending

package app

import "gotero/internal/connector"

const prefAutomaticTags = "automaticTags"

func (a *App) automaticTags() bool { return a.st.PrefBool(prefAutomaticTags, true) }

func (a *App) withoutAutomaticTags(datas []connector.ItemData) []connector.ItemData {
	if a.automaticTags() {
		return datas
	}
	out := make([]connector.ItemData, 0, len(datas))
	for _, d := range datas {
		kept := make([]connector.Tag, 0, len(d.Tags))
		for _, t := range d.Tags {
			if t.Type == 1 {
				continue
			}
			kept = append(kept, t)
		}
		if len(kept) != len(d.Tags) {
			d.Tags = kept
		}
		out = append(out, d)
	}
	return out
}

func withTagType(datas []connector.ItemData, typ int) []connector.ItemData {
	out := make([]connector.ItemData, 0, len(datas))
	for _, d := range datas {
		if len(d.Tags) > 0 {
			tags := make([]connector.Tag, len(d.Tags))
			copy(tags, d.Tags)
			for i := range tags {
				tags[i].Type = typ
			}
			d.Tags = tags
		}
		out = append(out, d)
	}
	return out
}

func (a *App) translatedTags(datas []connector.ItemData, forceTagType bool) []connector.ItemData {
	if !forceTagType {
		return withTagType(datas, 0)
	}
	if !a.automaticTags() {
		return a.withoutAutomaticTags(datas)
	}
	return withTagType(datas, 1)
}
