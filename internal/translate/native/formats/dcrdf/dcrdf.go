package dcrdf

import (
	"context"
	"sort"
	"strconv"

	"gotero/internal/translate/native"
	"gotero/internal/translate/native/formats/rdfcore"
)

const (
	ID       = "6e372642-ed9d-4934-b5d1-c11ac758ebb7"
	Label    = "Unqualified Dublin Core RDF"
	Target   = "rdf"
	Priority = 100

	nsDC       = "http://purl.org/dc/elements/1.1/"
	blankStart = 2406
)

func init() {
	native.Register(native.Format{
		ID:       ID,
		Label:    Label,
		Target:   Target,
		Priority: Priority,
		Export:   exportData,
	})
}

func exportData(ctx context.Context, in native.ExportInput) (string, error) {
	store := rdfcore.NewStore()
	store.SetBlankBase(blankStart)
	store.AddNamespace("dc", nsDC)

	for _, raw := range in.Items {
		item := applyBases(raw)
		itemType := text(item["itemType"])
		if itemType == "note" || itemType == "attachment" {
			continue
		}

		var resource rdfcore.Term
		if isbn := text(item["ISBN"]); isbn != "" {
			resource = rdfcore.NewSym("urn:isbn:" + isbn)
		} else if url := text(item["url"]); url != "" {
			resource = rdfcore.NewSym(url)
		} else {
			resource = store.NewBlank()
		}

		if title := text(item["title"]); title != "" {
			store.AddLiteral(resource, nsDC+"title", title)
		}
		store.AddLiteral(resource, nsDC+"type", itemType)
		for _, rawCreator := range asList(item["creators"]) {
			creator, _ := rawCreator.(map[string]any)
			if creator == nil {
				continue
			}
			lastName := text(creator["lastName"])
			if name := text(creator["name"]); name != "" {
				lastName = name
			}
			name := lastName
			if firstName := text(creator["firstName"]); firstName != "" {
				name += ", " + firstName
			}
			role := text(creator["creatorType"])
			if role == "author" {
				store.AddLiteral(resource, nsDC+"creator", name)
			} else {
				store.AddLiteral(resource, nsDC+"contributor", name)
			}
		}
		if value := text(item["source"]); value != "" {
			store.AddLiteral(resource, nsDC+"source", value)
		}
		if value := text(item["accessionNumber"]); value != "" {
			store.AddLiteral(resource, nsDC+"identifier", value)
		}
		if value := text(item["rights"]); value != "" {
			store.AddLiteral(resource, nsDC+"rights", value)
		}
		if value := text(item["publisher"]); value != "" {
			store.AddLiteral(resource, nsDC+"publisher", value)
		} else if value := text(item["distributor"]); value != "" {
			store.AddLiteral(resource, nsDC+"publisher", value)
		} else if value := text(item["institution"]); value != "" {
			store.AddLiteral(resource, nsDC+"publisher", value)
		}
		if value := text(item["date"]); value != "" {
			store.AddLiteral(resource, nsDC+"date", value)
		}
		if value := text(item["ISBN"]); value != "" {
			store.AddLiteral(resource, nsDC+"identifier", "ISBN "+value)
		}
		if value := text(item["ISSN"]); value != "" {
			store.AddLiteral(resource, nsDC+"identifier", "ISSN "+value)
		}
		if value := text(item["DOI"]); value != "" {
			store.AddLiteral(resource, nsDC+"identifier", "DOI "+value)
		}
		if value := text(item["callNumber"]); value != "" {
			store.AddLiteral(resource, nsDC+"identifier", value)
		}
		if value := text(item["archiveLocation"]); value != "" {
			store.AddLiteral(resource, nsDC+"coverage", value)
		}
		if value := text(item["medium"]); value != "" {
			store.AddLiteral(resource, nsDC+"format", value)
		}
	}
	return store.SerializeXML(), nil
}

func applyBases(item map[string]any) map[string]any {
	schema := native.Schema()
	itemType := text(item["itemType"])
	out := make(map[string]any, len(item)+4)
	for k, v := range item {
		out[k] = v
	}
	names := schema.Fields(itemType)
	for name := range item {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		value, ok := item[name]
		if !ok {
			continue
		}
		if base := schema.BaseField(itemType, name); base != "" && base != name {
			out[base] = value
		}
	}
	return out
}

func text(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		if x {
			return "true"
		}
		return ""
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	}
	return ""
}

func asList(v any) []any {
	if list, ok := v.([]any); ok {
		return list
	}
	return nil
}
