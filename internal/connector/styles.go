package connector

import (
	"context"
	"errors"
	"regexp"
	"strings"
)

var cslTitleRe = regexp.MustCompile(`(?s)<title[^>]*>(.*?)</title>`)

type TitleStyleInstaller struct{}

var ErrInvalidStyle = errors.New("Invalid style")

func (TitleStyleInstaller) InstallStyle(_ context.Context, style, origin string) (string, error) {
	if !strings.Contains(style, "<style") || !strings.Contains(style, "purl.org/net/xbiblio/csl") {
		return "", ErrInvalidStyle
	}
	m := cslTitleRe.FindStringSubmatch(style)
	if len(m) != 2 {
		return "", ErrInvalidStyle
	}
	title := strings.TrimSpace(m[1])
	if title == "" {
		return "", ErrInvalidStyle
	}
	return title, nil
}
