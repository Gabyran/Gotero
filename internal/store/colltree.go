package store

import "slices"

type CollectionNode struct {
	ID       int64
	Name     string
	Parent   int64
	Items    []string
	Children []CollectionNode
}

func (s *Store) ExportCollections(root int64) ([]CollectionNode, error) {
	libID := s.defaultLibrary()
	if root > 0 {
		ref, err := s.collRef(root)
		if err != nil {
			return nil, err
		}
		libID = ref.libID
	}
	r, err := s.Query(`SELECT id, name, parent FROM collections WHERE library=? ORDER BY name COLLATE NOCASE`, libID)
	if err != nil {
		return nil, err
	}
	nodes := map[int64]*CollectionNode{}
	var order []int64
	for r.Next() {
		n := &CollectionNode{ID: r.Int("id"), Name: r.Str("name"), Parent: r.Int("parent")}
		nodes[n.ID] = n
		order = append(order, n.ID)
	}
	ir, err := s.Query(`SELECT ci.coll AS coll, i.key AS key FROM collection_items ci
		JOIN items i ON i.id=ci.item
		JOIN collections c ON c.id=ci.coll
		WHERE c.library=? AND i.library=? AND i.deleted=0 AND i.parent=0 AND i.type<>'annotation'
		ORDER BY i.title COLLATE NOCASE`, libID, libID)
	if err != nil {
		return nil, err
	}
	for ir.Next() {
		if n := nodes[ir.Int("coll")]; n != nil {
			n.Items = append(n.Items, ir.Str("key"))
		}
	}
	byParent := map[int64][]*CollectionNode{}
	for _, id := range order {
		n := nodes[id]
		byParent[n.Parent] = append(byParent[n.Parent], n)
	}
	var build func(n *CollectionNode) CollectionNode
	build = func(n *CollectionNode) CollectionNode {
		out := CollectionNode{ID: n.ID, Name: n.Name, Parent: n.Parent, Items: slices.Clone(n.Items)}
		for _, c := range byParent[n.ID] {
			out.Children = append(out.Children, build(c))
		}
		return out
	}
	if root == CollAll {
		out := make([]CollectionNode, 0, len(byParent[0]))
		for _, n := range byParent[0] {
			out = append(out, build(n))
		}
		return out, nil
	}
	n := nodes[root]
	if n == nil {
		return nil, nil
	}
	return []CollectionNode{build(n)}, nil
}
