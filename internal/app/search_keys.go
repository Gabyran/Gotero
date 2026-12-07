//go:build mygo_v0_pending

package app

import (
	"strings"

	"gotero/internal/translate/native/search/gbooksisbn"
)

const prefGoogleBooksKey = "search.googleBooksKey"

func (a *App) applySearchKeys() {
	gbooksisbn.APIKey = func() string {
		if a.st == nil {
			return ""
		}
		return strings.TrimSpace(a.st.Pref(prefGoogleBooksKey, ""))
	}
}
