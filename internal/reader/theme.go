package reader

import (
	"encoding/json"
	"strconv"
	"strings"
)

const CustomThemesSetting = "readerCustomThemes"

type CustomTheme struct {
	ID           string `json:"id"`
	Label        string `json:"label"`
	Background   string `json:"background"`
	Foreground   string `json:"foreground"`
	InvertImages bool   `json:"invertImages,omitempty"`
}

func ParseCustomThemes(v any) []CustomTheme {
	if v == nil {
		return nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var list []CustomTheme
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil
	}
	out := make([]CustomTheme, 0, len(list))
	for _, t := range list {
		if t.Valid() {
			out = append(out, t)
		}
	}
	return out
}

func (c CustomTheme) Valid() bool {
	return c.ID != "" && strings.TrimSpace(c.Label) != "" &&
		ValidThemeColor(c.Background) && ValidThemeColor(c.Foreground)
}

func ValidThemeColor(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for _, r := range s[1:] {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F') {
			return false
		}
	}
	return true
}

func NextCustomThemeID(list []CustomTheme) string {
	taken := make(map[string]bool, len(list))
	for _, t := range list {
		taken[t.ID] = true
	}
	for i := 1; ; i++ {
		id := "custom" + strconv.Itoa(i)
		if !taken[id] {
			return id
		}
	}
}
