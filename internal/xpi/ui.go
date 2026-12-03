package xpi

type Selection struct {
	ItemIDs      []int64
	CollectionID int64
	LibraryID    int
	ReaderItemID int64
}

type UI interface {
	Notify(plugin, text string)
	Alert(plugin, title, text string)
	Confirm(plugin, title, text string) bool
	Prompt(plugin, title, text, value string) (string, bool)
	OpenURL(url string)
	ShowFile(path string)
}

type noUI struct{}

func (noUI) Notify(string, string)                                {}
func (noUI) Alert(string, string, string)                         {}
func (noUI) Confirm(string, string, string) bool                  { return false }
func (noUI) Prompt(string, string, string, string) (string, bool) { return "", false }
func (noUI) OpenURL(string)                                       {}
func (noUI) ShowFile(string)                                      {}
