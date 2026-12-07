//go:build mygo_v0_pending

package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestListOrderAfterDateEdit(t *testing.T) {
	a, _ := editApp(t)
	a.sort, a.desc = "date", false
	a.reload()
	if got := rowTitles(a); !sameTitles(got, []string{"Geografía de la niebla", "Selección de poemas"}) {
		t.Fatalf("date sort before edit: %v", got)
	}

	pickItem(t, a, "Geografía de la niebla")
	tt := editTester(a)
	click(t, tt, "编辑日期")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("2010")
	tt.Key(0, ui.KeyEnter)
	settle(tt, 3)

	if got := rowTitles(a); !sameTitles(got, []string{"Selección de poemas", "Geografía de la niebla"}) {
		t.Fatalf("date sort after edit: %v", got)
	}
}
