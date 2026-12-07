//go:build mygo_v0_pending

package app

import "strconv"

var paneSectionNames = map[int]string{
	secInfo:        "info",
	secAbstract:    "abstract",
	secAttachments: "attachments",
	secNotes:       "notes",
	secTags:        "tags",
	secAnnotations: "annotations",
	secLibColl:     "libraries-collections",
	secRelated:     "related",
	secBacklinks:   "backlinks",
}

func panePrefKey(section int) string {
	return "panes." + paneSectionNames[section] + ".open"
}

func (a *App) loadPaneSections() {
	for i, name := range paneSectionNames {
		a.shut[i] = a.st.Pref("panes."+name+".open", "true") == "false"
	}
}

func (a *App) setPaneOpen(section int, open bool) {
	if open == !a.shut[section] {
		return
	}
	a.shut[section] = !open
	if _, ok := paneSectionNames[section]; !ok {
		return
	}
	if err := a.st.SetPref(panePrefKey(section), strconv.FormatBool(open)); err != nil {
		a.logf("pane pref: %v", err)
	}
}
