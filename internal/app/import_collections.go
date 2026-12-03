package app

import (
	"strconv"
	"strings"
	"time"

	"gotero/internal/connector"
	"gotero/internal/translate"
)

func (a *App) importCollectionTree(lib int, root int64, saved []connector.Item, colls []translate.Collection) error {
	ids, err := a.savedImportIDs(lib, saved)
	if err != nil {
		return err
	}
	if root != 0 {
		inFile := map[string]bool{}
		markImportItems(colls, inFile)
		rest := make([]int64, 0, len(saved))
		for _, it := range saved {
			if id := ids[it.Key]; id != 0 && !inFile[it.Key] {
				rest = append(rest, id)
			}
		}
		if len(rest) > 0 {
			if _, err := a.st.AddToCollection(root, rest); err != nil {
				return err
			}
		}
	}
	return a.createImportCollections(lib, root, colls, ids)
}

func (a *App) savedImportIDs(lib int, saved []connector.Item) (map[string]int64, error) {
	ids := make(map[string]int64, len(saved))
	for _, it := range saved {
		id, err := a.st.ItemIDByKey(lib, it.Key)
		if err != nil {
			return nil, err
		}
		if id != 0 {
			ids[it.Key] = id
		}
	}
	return ids, nil
}

func markImportItems(colls []translate.Collection, keys map[string]bool) {
	for _, c := range colls {
		for _, key := range c.Items {
			keys[key] = true
		}
		markImportItems(c.Children, keys)
	}
}

func (a *App) createImportCollections(lib int, parent int64, colls []translate.Collection, ids map[string]int64) error {
	for _, c := range colls {
		name := strings.TrimSpace(c.Name)
		if name == "" {
			continue
		}
		id, err := a.st.CreateCollectionIn(int64(lib), name, parent)
		if err != nil {
			return err
		}
		items := make([]int64, 0, len(c.Items))
		for _, key := range c.Items {
			if item := ids[key]; item != 0 {
				items = append(items, item)
			}
		}
		if len(items) > 0 {
			if _, err := a.st.AddToCollection(id, items); err != nil {
				return err
			}
		}
		if err := a.createImportCollections(lib, id, c.Children, ids); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) uniqueImportCollectionName(lib int64, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "导入"
	}
	colls, err := a.st.ListCollectionsIn(lib)
	if err != nil {
		return "", err
	}
	used := make(map[string]bool, len(colls))
	for _, c := range colls {
		used[c.Name] = true
	}
	if !used[name] {
		return name, nil
	}
	base := name + " " + time.Now().Format("2006-01-02 15:04:05")
	out := base
	for i := 2; used[out]; i++ {
		out = base + " " + strconv.Itoa(i)
	}
	return out, nil
}
