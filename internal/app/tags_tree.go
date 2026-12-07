//go:build mygo_v0_pending

package app

import (
	"sort"
	"strings"

	"gotero/internal/store"
)

const (
	tagSortName   = "name"
	tagSortCount  = "count"
	tagSortRecent = "recent"
)

type tagInfo struct {
	isTag  bool
	auto   bool
	color  string
	count  int
	recent int64
}

type tagRow struct {
	path   string
	label  string
	depth  int
	kids   bool
	open   bool
	pinned bool
	isTag  bool
	auto   bool
	color  string
	count  int
	recent int64
}

type tagTreeOpts struct {
	sep    string
	order  string
	pinned []string
	folded map[string]bool
	fold   map[string]string
}

func tagParts(name, sep string) ([]string, bool) {
	if sep == "" {
		return nil, false
	}
	raw := strings.Split(name, sep)
	parts := make([]string, 0, len(raw))
	for _, p := range raw {
		p = strings.TrimSpace(p)
		if p == "" {
			return nil, false
		}
		parts = append(parts, p)
	}
	if len(parts) < 2 {
		return nil, false
	}
	return parts, true
}

func tagPath(name, sep string) (string, bool) {
	parts, ok := tagParts(name, sep)
	if !ok {
		return name, false
	}
	return strings.Join(parts, sep), true
}

func tagPathOf(name string, opts tagTreeOpts) string {
	if p, ok := tagPath(name, opts.sep); ok {
		return p
	}
	return name
}

func tagAncestors(name, sep string) []string {
	parts, ok := tagParts(name, sep)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(parts)-1)
	for i := 1; i < len(parts); i++ {
		out = append(out, strings.Join(parts[:i], sep))
	}
	return out
}

func tagFilterNames(root, sep string, names []string) []string {
	out := make([]string, 0, 4)
	if p, ok := tagPath(root, sep); ok {
		root = p
	}
	prefix := root + sep
	for _, name := range names {
		p := tagPathOf(name, tagTreeOpts{sep: sep})
		if p == root || (sep != "" && strings.HasPrefix(p, prefix)) {
			out = append(out, name)
		}
	}
	return out
}

func foldCached(cache map[string]string, s string) string {
	if v, ok := cache[s]; ok {
		return v
	}
	v := store.Fold(s)
	if cache != nil {
		cache[s] = v
	}
	return v
}

func tagSorter(order string, info map[string]tagInfo, fold map[string]string) func(a, b string) bool {
	return func(a, b string) bool {
		switch order {
		case tagSortCount:
			ca, cb := info[a].count, info[b].count
			if ca != cb {
				return ca > cb
			}
		case tagSortRecent:
			ra, rb := info[a].recent, info[b].recent
			if ra != rb {
				return ra > rb
			}
		}
		x, y := foldCached(fold, a), foldCached(fold, b)
		if x != y {
			return x < y
		}
		return a < b
	}
}

type tagNode struct {
	path   string
	label  string
	depth  int
	parent string
	kids   []string
}

func buildTagTree(names []string, info map[string]tagInfo, opts tagTreeOpts) []tagRow {
	nodes := map[string]*tagNode{}
	roots := map[string]bool{}
	ensure := func(path string, depth int, parent, label string) *tagNode {
		if n, ok := nodes[path]; ok {
			return n
		}
		n := &tagNode{path: path, label: label, depth: depth, parent: parent}
		nodes[path] = n
		if parent == "" {
			roots[path] = true
		} else if p := nodes[parent]; p != nil {
			p.kids = append(p.kids, path)
		}
		return n
	}
	for _, name := range names {
		parts, ok := tagParts(name, opts.sep)
		if !ok {
			ensure(name, 0, "", name)
			continue
		}
		cur, parent := "", ""
		for i, p := range parts {
			if i == 0 {
				cur = p
			} else {
				cur = cur + opts.sep + p
			}
			ensure(cur, i, parent, p)
			parent = cur
		}
	}

	pinIdx := map[string]int{}
	var pinOrder []string
	for _, p := range opts.pinned {
		path := tagPathOf(p, opts)
		if _, ok := pinIdx[path]; ok {
			continue
		}
		if _, ok := nodes[path]; !ok {
			continue
		}
		pinIdx[path] = len(pinOrder)
		pinOrder = append(pinOrder, path)
	}

	less := tagSorter(opts.order, info, opts.fold)
	order := func(list []string) {
		if len(list) < 2 {
			return
		}
		sort.SliceStable(list, func(i, j int) bool { return less(list[i], list[j]) })
	}
	byPin := func(list []string) []string {
		if len(pinIdx) == 0 || len(list) < 2 {
			return list
		}
		pinned := make([]string, 0, len(list))
		rest := make([]string, 0, len(list))
		for _, p := range list {
			if _, ok := pinIdx[p]; ok {
				pinned = append(pinned, p)
			} else {
				rest = append(rest, p)
			}
		}
		if len(pinned) == 0 {
			return list
		}
		if len(pinned) > 1 {
			sort.SliceStable(pinned, func(i, j int) bool { return pinIdx[pinned[i]] < pinIdx[pinned[j]] })
		}
		return append(pinned, rest...)
	}

	var rootList []string
	for p := range roots {
		rootList = append(rootList, p)
	}
	order(rootList)
	for _, n := range nodes {
		order(n.kids)
		n.kids = byPin(n.kids)
	}

	promoted := map[string]bool{}
	var promotedList []string
	for _, p := range pinOrder {
		n := nodes[p]
		parentPinned := false
		for a := n.parent; a != ""; a = nodes[a].parent {
			if _, ok := pinIdx[a]; ok {
				parentPinned = true
				break
			}
		}
		if parentPinned {
			continue
		}
		promoted[p] = true
		promotedList = append(promotedList, p)
	}
	if len(promoted) > 0 {
		var keep []string
		for _, p := range rootList {
			if !promoted[p] {
				keep = append(keep, p)
			}
		}
		rootList = byPin(append(promotedList, keep...))
	}

	var rows []tagRow
	var walk func(path string, depth int)
	walk = func(path string, depth int) {
		n := nodes[path]
		if n == nil {
			return
		}
		inf := info[path]
		_, pinned := pinIdx[path]
		row := tagRow{
			path:   path,
			label:  n.label,
			depth:  depth,
			kids:   len(n.kids) > 0,
			open:   !opts.folded[path],
			pinned: pinned,
			isTag:  inf.isTag,
			auto:   inf.auto,
			color:  inf.color,
			count:  inf.count,
			recent: inf.recent,
		}
		if pinned && n.depth > 0 {
			row.label = path
		}
		rows = append(rows, row)
		if !row.open {
			return
		}
		for _, k := range n.kids {
			if promoted[k] {
				continue
			}
			walk(k, depth+1)
		}
	}
	for _, p := range rootList {
		walk(p, 0)
	}
	return rows
}
