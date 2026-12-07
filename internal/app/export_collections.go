//go:build mygo_v0_pending

package app

import (
	"gotero/internal/store"
	"gotero/internal/translate"
)

func formatExportsCollections(f exportFormat) bool {
	switch v := f.config["getCollections"].(type) {
	case bool:
		return v
	case string:
		return v == "true"
	}
	return false
}

func (a *App) exportCollections(coll int64) ([]translate.Collection, error) {
	nodes, err := a.st.ExportCollections(coll)
	if err != nil {
		return nil, err
	}
	return exportCollectionTree(nodes), nil
}

func exportCollectionTree(nodes []store.CollectionNode) []translate.Collection {
	out := make([]translate.Collection, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, translate.Collection{
			ID:       n.ID,
			Name:     n.Name,
			Items:    n.Items,
			Children: exportCollectionTree(n.Children),
		})
	}
	return out
}
