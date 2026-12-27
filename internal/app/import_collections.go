package app

import (
	"strconv"
	"strings"
	"time"

	"gotero/internal/connector"
	"gotero/internal/translate"
)

func (a *App) importCollectionTree(lib int, root int64, saved []connector.Item, colls []translate.Collection) error {
	ids, topKeys, err := a.savedTopImportIDs(lib, saved)
	if err != nil {
		return err
	}
	if root != 0 {
		inFile := map[string]bool{}
		markImportItems(colls, inFile)
		rest := make([]int64, 0, len(saved))
		seen := make(map[int64]bool, len(saved))
		for _, it := range saved {
			if !topKeys[it.Key] {
				continue
			}
			if id := ids[it.Key]; id != 0 && !inFile[it.Key] && !seen[id] {
				seen[id] = true
				rest = append(rest, id)
			}
		}
		if len(rest) > 0 {
			if _, err := a.st.AddToCollection(root, rest); err != nil {
				return err
			}
		}
	}
	return a.createImportCollections(lib, root, colls, ids, topKeys)
}

func (a *App) savedImportIDs(lib int, saved []connector.Item) (map[string]int64, error) {
	keys := make([]string, 0, len(saved))
	for _, it := range saved {
		if it.Key != "" {
			keys = append(keys, it.Key)
		}
	}
	return a.st.ItemIDsByKeys(lib, keys)
}

func (a *App) savedTopImportIDs(lib int, saved []connector.Item) (map[string]int64, map[string]bool, error) {
	keys := make([]string, 0, len(saved))
	topKeys := make(map[string]bool, len(saved))
	for _, it := range saved {
		if it.Key == "" || it.Data.ParentItem != "" {
			continue
		}
		if !topKeys[it.Key] {
			topKeys[it.Key] = true
			keys = append(keys, it.Key)
		}
	}
	ids, err := a.st.ItemIDsByKeys(lib, keys)
	return ids, topKeys, err
}

func markImportItems(colls []translate.Collection, keys map[string]bool) {
	for _, c := range colls {
		for _, key := range c.Items {
			keys[key] = true
		}
		markImportItems(c.Children, keys)
	}
}

func (a *App) createImportCollections(lib int, parent int64, colls []translate.Collection, ids map[string]int64, topKeys map[string]bool) error {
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
		seen := make(map[int64]bool, len(c.Items))
		for _, key := range c.Items {
			if !topKeys[key] {
				continue
			}
			if item := ids[key]; item != 0 && !seen[item] {
				seen[item] = true
				items = append(items, item)
			}
		}
		if len(items) > 0 {
			if _, err := a.st.AddToCollection(id, items); err != nil {
				return err
			}
		}
		if err := a.createImportCollections(lib, id, c.Children, ids, topKeys); err != nil {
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
