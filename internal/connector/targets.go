package connector

import (
	"sort"
	"strings"
)

type orderedCollection struct {
	Collection
	ParentID string
	Path     []string
}

// orderCollectionsForTargets returns collections in deterministic DFS pre-order
// with normalized 1-based tree levels (library=0, top-level collection=1, child=2, ...),
// parent treeViewID, and ancestor name path.
func orderCollectionsForTargets(lib Library, colls []Collection) []orderedCollection {
	if len(colls) == 0 {
		return nil
	}
	byKey := make(map[string]int, len(colls))
	for i, c := range colls {
		if c.Key != "" {
			byKey[c.Key] = i
		}
	}

	children := make(map[int][]int, len(colls)+1)
	for i, c := range colls {
		parentIdx := -1
		if c.ParentKey != "" {
			if p, ok := byKey[c.ParentKey]; ok && p != i {
				parentIdx = p
			}
		}
		children[parentIdx] = append(children[parentIdx], i)
	}

	for parentIdx := range children {
		kids := children[parentIdx]
		sort.SliceStable(kids, func(a, b int) bool {
			ca, cb := colls[kids[a]], colls[kids[b]]
			la, lb := strings.ToLower(ca.Name), strings.ToLower(cb.Name)
			if la != lb {
				return la < lb
			}
			if ca.Name != cb.Name {
				return ca.Name < cb.Name
			}
			if ca.ID != cb.ID {
				return ca.ID < cb.ID
			}
			return ca.Key < cb.Key
		})
	}

	libTreeID := lib.TreeViewID()
	out := make([]orderedCollection, 0, len(colls))
	visited := make([]bool, len(colls))

	var walk func(parentIdx, level int, parentTreeID string, prefix []string)
	walk = func(parentIdx, level int, parentTreeID string, prefix []string) {
		for _, idx := range children[parentIdx] {
			if visited[idx] {
				continue
			}
			visited[idx] = true
			c := colls[idx]
			c.Level = level
			path := make([]string, len(prefix)+1)
			copy(path, prefix)
			path[len(prefix)] = c.Name
			out = append(out, orderedCollection{
				Collection: c,
				ParentID:   parentTreeID,
				Path:       path,
			})
			walk(idx, level+1, c.TreeViewID(), path)
		}
	}

	walk(-1, 1, libTreeID, nil)

	// Defensive fallback for any cyclic parent pointers.
	for i := range colls {
		if visited[i] {
			continue
		}
		visited[i] = true
		c := colls[i]
		c.Level = 1
		path := []string{c.Name}
		out = append(out, orderedCollection{
			Collection: c,
			ParentID:   libTreeID,
			Path:       path,
		})
		walk(i, 2, c.TreeViewID(), path)
	}

	return out
}
