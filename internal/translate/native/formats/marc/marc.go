package marc

import (
	"context"
	"regexp"
	"strings"

	"gotero/internal/translate/native"
	"gotero/internal/zschema"
)

const marcID = "a6ee60df-1ddc-4aae-bb25-45e0537be973"

var marcLeaderRe = regexp.MustCompile(`^[0-9]{5}[a-z ]{3}$`)

func init() {
	native.Register(native.Format{
		ID:       marcID,
		Label:    "MARC",
		Target:   "marc",
		Priority: 100,
		Detect:   detectMARC,
		Import:   importMARC,
	})
}

func detectMARC(text string) bool {
	if len(text) < 8 {
		return false
	}
	return marcLeaderRe.MatchString(text[:8])
}

func Parse(text string) []map[string]any {
	items := []map[string]any{}
	parts := strings.Split(text, recordTerminator)
	if len(parts) > 1 {
		parts = parts[:len(parts)-1]
	} else {
		return items
	}
	for _, part := range parts {
		if part == "" {
			continue
		}
		rec := newRecord()
		rec.importBinary(part)
		item := newItem()
		rec.translate(item)
		items = append(items, item)
	}
	return items
}

func importMARC(_ context.Context, in native.ImportInput) (*native.ImportOutput, error) {
	return &native.ImportOutput{Items: native.APIJSONAll(Parse(in.Text))}, nil
}

func nativeSchema() *zschema.Schema {
	return native.Schema()
}
