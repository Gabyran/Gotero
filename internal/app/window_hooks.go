package app

type tabKind string

const (
	tabReader   tabKind = ""
	tabLibrary  tabKind = "lib"
	tabNote     tabKind = "note"
	tabAdvanced tabKind = "adv"
)

var tabBodies = map[tabKind]func(*App, *readerTab){}

var quickSearchTrailing []func(*App)
