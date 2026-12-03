package reader

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const (
	AnnotColorMax     = 12
	AnnotColorMin     = 1
	AnnotColorNameMax = 20
)

type AnnotColor struct {
	Value string `json:"value"`
	Name  string `json:"name"`
}

var DefaultAnnotColors = []AnnotColor{
	{Value: "#ffd400", Name: "黄色"},
	{Value: "#ff6666", Name: "红色"},
	{Value: "#5fb236", Name: "绿色"},
	{Value: "#2ea8e5", Name: "蓝色"},
	{Value: "#a28ae5", Name: "紫色"},
	{Value: "#e56eee", Name: "洋红色"},
	{Value: "#f19837", Name: "橙色"},
	{Value: "#aaaaaa", Name: "灰色"},
}

func DefaultAnnotColorsCopy() []AnnotColor {
	out := make([]AnnotColor, len(DefaultAnnotColors))
	copy(out, DefaultAnnotColors)
	return out
}

func IsDefaultAnnotColors(list []AnnotColor) bool {
	if len(list) != len(DefaultAnnotColors) {
		return false
	}
	for i, c := range list {
		if c.Value != DefaultAnnotColors[i].Value || c.Name != DefaultAnnotColors[i].Name {
			return false
		}
	}
	return true
}

func ParseAnnotColorHex(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if len(s) == 0 || s[0] != '#' {
		return "", false
	}
	digits := s[1:]
	if len(digits) != 3 && len(digits) != 6 {
		return "", false
	}
	for i := 0; i < len(digits); i++ {
		c := digits[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return "", false
		}
	}
	if len(digits) == 3 {
		digits = string([]byte{digits[0], digits[0], digits[1], digits[1], digits[2], digits[2]})
	}
	return "#" + digits, true
}

func DefaultAnnotColorName(value string) string {
	hex, ok := ParseAnnotColorHex(value)
	if !ok {
		return ""
	}
	for _, c := range DefaultAnnotColors {
		if c.Value == hex {
			return c.Name
		}
	}
	return ""
}

func AnnotColorNameIn(list []AnnotColor, value string) string {
	hex, ok := ParseAnnotColorHex(value)
	if !ok {
		return ""
	}
	for _, c := range list {
		if c.Value == hex {
			return c.Name
		}
	}
	return ""
}

func ValidateAnnotColors(list []AnnotColor) ([]AnnotColor, error) {
	switch {
	case len(list) < AnnotColorMin:
		return nil, errors.New("至少要留一种颜色")
	case len(list) > AnnotColorMax:
		return nil, fmt.Errorf("最多只能有 %d 种颜色", AnnotColorMax)
	}
	out := make([]AnnotColor, 0, len(list))
	seen := make(map[string]bool, len(list))
	for i, c := range list {
		hex, ok := ParseAnnotColorHex(c.Value)
		if !ok {
			return nil, fmt.Errorf("第 %d 个颜色的值「%s」不是 #rrggbb", i+1, c.Value)
		}
		if seen[hex] {
			return nil, fmt.Errorf("颜色 %s 重复了", hex)
		}
		seen[hex] = true
		name := strings.TrimSpace(c.Name)
		if name == "" {
			name = DefaultAnnotColorName(hex)
		}
		if name == "" {
			name = hex
		}
		if len([]rune(name)) > AnnotColorNameMax {
			return nil, fmt.Errorf("颜色名最多 %d 个字", AnnotColorNameMax)
		}
		out = append(out, AnnotColor{Value: hex, Name: name})
	}
	return out, nil
}

func ParseAnnotColors(raw string) ([]AnnotColor, error) {
	if strings.TrimSpace(raw) == "" {
		return DefaultAnnotColorsCopy(), nil
	}
	var list []AnnotColor
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return nil, fmt.Errorf("颜色设置读不出来：%w", err)
	}
	return ValidateAnnotColors(list)
}

func EncodeAnnotColors(list []AnnotColor) (string, error) {
	ok, err := ValidateAnnotColors(list)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(ok)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
