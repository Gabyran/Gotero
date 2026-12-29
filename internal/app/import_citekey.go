package app

import (
	"strings"

	"gotero/internal/citekey"
	"gotero/internal/connector"
)

func (a *App) renameClashingCitationKeys(lib int, datas []connector.ItemData) ([]string, error) {
	var keyed []int
	for i, d := range datas {
		if d.Field("citationKey") != "" {
			keyed = append(keyed, i)
		}
	}
	if len(keyed) == 0 {
		return nil, nil
	}
	existing, err := a.st.CitationKeys()
	if err != nil {
		return nil, err
	}
	taken := existing[int64(lib)]
	if taken == nil {
		taken = map[string]bool{}
	}
	var clashing []int
	for _, i := range keyed {
		folded := strings.ToLower(datas[i].Field("citationKey"))
		if taken[folded] {
			clashing = append(clashing, i)
			continue
		}
		taken[folded] = true
	}
	renamed := make([]string, 0, len(clashing))
	for _, i := range clashing {
		old := datas[i].Field("citationKey")
		key := citekey.Unique(old, taken)
		taken[strings.ToLower(key)] = true
		datas[i].SetField("citationKey", key)
		renamed = append(renamed, old+" → "+key)
	}
	return renamed, nil
}
