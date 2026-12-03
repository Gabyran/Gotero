package marc

import (
	"context"
	"strings"

	"gotero/internal/translate/native"
)

const marcXMLID = "edd87d07-9194-42f8-b2ad-997c4c7deefd"

func init() {
	native.Register(native.Format{
		ID:       marcXMLID,
		Label:    "MARCXML",
		Target:   "xml",
		Priority: 100,
		Detect:   detectMARCXML,
		Import:   importMARCXML,
	})
}

func detectMARCXML(text string) bool {
	seen := 0
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" {
			continue
		}
		if strings.Contains(line, `xmlns:marc="http://www.loc.gov/MARC21/slim"`) ||
			strings.Contains(line, `xmlns="http://www.loc.gov/MARC21/slim"`) ||
			strings.Contains(line, `xmlns:marc='http://www.loc.gov/MARC21/slim'`) ||
			strings.Contains(line, `xmlns='http://www.loc.gov/MARC21/slim'`) {
			return true
		}
		seen++
		if seen > 6 {
			return false
		}
	}
	return false
}

func ParseMARCXML(text string) ([]map[string]any, error) {
	root, err := parseXMLTree(text)
	if err != nil {
		return nil, err
	}
	items := []map[string]any{}
	for _, rec := range parseMARCXMLTree(root) {
		item := newItem()
		rec.translate(item)
		items = append(items, item)
	}
	return items, nil
}

func importMARCXML(_ context.Context, in native.ImportInput) (*native.ImportOutput, error) {
	items, err := ParseMARCXML(in.Text)
	if err != nil {
		return nil, err
	}
	return &native.ImportOutput{Items: native.APIJSONAll(items)}, nil
}
