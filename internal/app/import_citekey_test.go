package app

import (
	"context"
	"strings"
	"testing"

	"gotero/internal/citekey"
	"gotero/internal/connector"
	"gotero/internal/translate/native"
)

const tunedConferenceBib = `@inproceedings{vaswani2017mine,
  author = {Vaswani, Ashish and Shazeer, Noam},
  title = {Attention Is All You Need},
  booktitle = {Proc. NIPS},
  year = {2017}
}
@misc{张三:2020_notes,
  author = {张三},
  title = {深度学习综述},
  year = {2020}
}
`

func citationKeysByTitle(t *testing.T, a *App) map[string]string {
	t.Helper()
	items, err := a.st.Items(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, it := range items {
		out[it.Data.Title] = it.Data.Field("citationKey")
	}
	return out
}

func requireCitationKeys(t *testing.T, a *App, want map[string]string) {
	t.Helper()
	got := citationKeysByTitle(t, a)
	for title, key := range want {
		if got[title] != key {
			t.Errorf("citation key of %q = %q, want %q", title, got[title], key)
		}
	}
	if len(got) != len(want) {
		t.Errorf("items %v, want %v", got, want)
	}
}

func TestImportBibFileKeepsCitationKeys(t *testing.T) {
	a := importTestApp(t, native.NewService(nil))
	path := tempImportFile(t, t.TempDir(), "refs.bib", tunedConferenceBib)
	importWithDialog(t, a, path)
	if _, err := citekey.Assign(context.Background(), a.st); err != nil {
		t.Fatal(err)
	}
	requireCitationKeys(t, a, map[string]string{
		"Attention Is All You Need": "vaswani2017mine",
		"深度学习综述":                    "张三:2020_notes",
	})
	if strings.Contains(a.status, "引用键") {
		t.Errorf("status mentions citation keys without a clash: %q", a.status)
	}
}

func TestImportClipboardBibKeepsCitationKeys(t *testing.T) {
	a := importTestApp(t, native.NewService(nil))
	a.imp.clipText = func() string { return tunedConferenceBib }
	a.importFromClipboard()
	a.imp.wg.Wait()
	requireCitationKeys(t, a, map[string]string{
		"Attention Is All You Need": "vaswani2017mine",
		"深度学习综述":                    "张三:2020_notes",
	})
}

func TestDroppedBibFileKeepsCitationKeys(t *testing.T) {
	a := importTestApp(t, native.NewService(nil))
	path := tempImportFile(t, t.TempDir(), "refs.bib", tunedConferenceBib)
	if _, err := a.importInto(context.Background(), dropTarget{lib: 1}, path); err != nil {
		t.Fatal(err)
	}
	requireCitationKeys(t, a, map[string]string{
		"Attention Is All You Need": "vaswani2017mine",
		"深度学习综述":                    "张三:2020_notes",
	})
}

func TestImportBibRenamesOnlyClashingNewCitationKeys(t *testing.T) {
	a := importTestApp(t, native.NewService(nil))
	if _, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType: "book", Title: "Already here", Extra: map[string]any{"citationKey": "Doe2020"},
	}}); err != nil {
		t.Fatal(err)
	}
	path := tempImportFile(t, t.TempDir(), "refs.bib", `@article{doe2020,
  title = {Clashes with library}, year = {2020}
}
@article{roe2019,
  title = {First in file}, year = {2019}
}
@article{roe2019,
  title = {Second in file}, year = {2019}
}
@article{roe2019a,
  title = {Already suffixed}, year = {2019}
}
@article{poe2018,
  title = {No clash}, year = {2018}
}
`)
	importWithDialog(t, a, path)
	requireCitationKeys(t, a, map[string]string{
		"Already here":         "Doe2020",
		"Clashes with library": "doe2020a",
		"First in file":        "roe2019",
		"Second in file":       "roe2019b",
		"Already suffixed":     "roe2019a",
		"No clash":             "poe2018",
	})
	if want := "2 个引用键重复，已改名：doe2020 → doe2020a、roe2019 → roe2019b"; !strings.Contains(a.status, want) {
		t.Errorf("status %q, want it to contain %q", a.status, want)
	}
}

func TestBrowserCaptureIgnoresWebsiteCitationKeys(t *testing.T) {
	a, _ := freshApp(t)
	a.transSvc = native.NewService(nil)
	datas, err := a.Import(context.Background(), "@article{10.1145/3295222,\n title = {From a publisher page}, year = {2017}\n}")
	if err != nil {
		t.Fatal(err)
	}
	if len(datas) != 1 || datas[0].Field("citationKey") != "" {
		t.Fatalf("captured items %+v", datas)
	}
}
