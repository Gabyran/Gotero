package store

import (
	"fmt"
	"net/url"
	"sort"
	"strings"

	"gotero/internal/itemdata"
)

func isWebLinkAttachment(d map[string]any) bool {
	if itemdata.String(d["itemType"]) != "attachment" {
		return false
	}
	mode := strings.TrimSpace(itemdata.String(d["linkMode"]))
	if n, ok := linkModeNames[mode]; ok {
		mode = n
	}
	return mode == "linked_url"
}

func normalizeWebLinkURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return raw
	}
	u.Scheme = strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if (u.Scheme == "http" && port == "80") || (u.Scheme == "https" && port == "443") {
		port = ""
	}
	if port != "" {
		u.Host = host + ":" + port
	} else {
		u.Host = host
	}
	if u.Path != "" {
		u.Path = strings.TrimRight(u.Path, "/")
	}
	return u.String()
}

func (s *Store) MergeItems(master int64, others []int64, fields map[string]string) error {
	mref, err := s.itemRef(master)
	if err != nil {
		return err
	}
	seen := map[int64]bool{}
	keys := make([]string, 0, len(others))
	for _, o := range others {
		if o == master || seen[o] {
			return fmt.Errorf("store: cannot merge item %d with itself", master)
		}
		seen[o] = true
		ref, err := s.itemRef(o)
		if err != nil {
			return err
		}
		if ref.typ != mref.typ {
			return fmt.Errorf("store: cannot merge %s into %s", ref.typ, mref.typ)
		}
		keys = append(keys, ref.key)
	}
	if len(others) == 0 {
		return nil
	}
	prefix, err := s.ItemURIPrefix()
	if err != nil {
		return err
	}
	masterURI := prefix + "items/" + mref.key
	otherURIs := make([]string, len(others))
	skip := map[string]bool{masterURI: true}
	for i := range others {
		otherURIs[i] = prefix + "items/" + keys[i]
		skip[otherURIs[i]] = true
	}
	md, err := s.ItemData(master)
	if err != nil {
		return err
	}
	otherDatas := make([]map[string]any, len(others))
	masterWebLink := mref.typ == "attachment" && isWebLinkAttachment(md)
	masterURL := normalizeWebLinkURL(itemdata.String(md["url"]))
	for i, o := range others {
		od, err := s.ItemData(o)
		if err != nil {
			return err
		}
		if mref.typ == "attachment" {
			otherWebLink := isWebLinkAttachment(od)
			if masterWebLink || otherWebLink {
				if !masterWebLink || !otherWebLink {
					return fmt.Errorf("store: cannot merge web link attachment with non-web-link attachment")
				}
				otherURL := normalizeWebLinkURL(itemdata.String(od["url"]))
				if masterURL == "" || otherURL == "" || masterURL != otherURL {
					return fmt.Errorf("store: cannot merge web link attachments with different URLs")
				}
			}
		}
		otherDatas[i] = od
	}
	seenWebLinks := map[string]bool{}
	if masterKids, err := s.childIDs([]int64{master}); err == nil {
		for _, mkid := range masterKids {
			kref, err := s.itemRef(mkid)
			if err != nil || kref.deleted {
				continue
			}
			kd, err := s.ItemData(mkid)
			if err != nil {
				continue
			}
			if isWebLinkAttachment(kd) {
				if nu := normalizeWebLinkURL(itemdata.String(kd["url"])); nu != "" {
					seenWebLinks[nu] = true
				}
			}
		}
	}
	tags := mergeTagSet(md["tags"])
	rels := mergeRelationMap(md["relations"])
	for pred, objs := range rels {
		rels[pred] = mergeWithout(objs, skip)
	}
	type inbound struct {
		item int64
		pred string
		old  string
	}
	var back []inbound
	colls := map[int64]bool{}
	for i, o := range others {
		od := otherDatas[i]
		for name, typ := range mergeTagSet(od["tags"]) {
			if _, ok := tags[name]; !ok {
				tags[name] = typ
			}
		}
		for pred, objs := range mergeRelationMap(od["relations"]) {
			for _, obj := range objs {
				if skip[obj] {
					continue
				}
				rels[pred] = mergeAppend(rels[pred], obj)
			}
		}
		list, err := s.ItemCollections(o)
		if err != nil {
			return err
		}
		for _, c := range list {
			colls[c] = true
		}
		kids, err := s.childIDs([]int64{o})
		if err != nil {
			return err
		}
		key := mref.key
		for _, kid := range kids {
			kref, err := s.itemRef(kid)
			if err != nil {
				return err
			}
			if kref.deleted {
				continue
			}
			kd, err := s.ItemData(kid)
			if err != nil {
				return err
			}
			if isWebLinkAttachment(kd) {
				nu := normalizeWebLinkURL(itemdata.String(kd["url"]))
				if nu != "" {
					if seenWebLinks[nu] {
						continue
					}
					seenWebLinks[nu] = true
				}
			}
			if err := s.EditItem(kid, func(d map[string]any) error {
				d["parentItem"] = key
				return nil
			}); err != nil {
				return err
			}
		}
		r, err := s.Query(`SELECT item AS id, predicate AS p FROM relations WHERE object=?`, otherURIs[i])
		if err != nil {
			return err
		}
		for r.Next() {
			if id := r.Int("id"); id != master {
				back = append(back, inbound{item: id, pred: r.Str("p"), old: otherURIs[i]})
			}
		}
	}
	for c := range colls {
		if _, err := s.AddToCollection(c, []int64{master}); err != nil {
			return err
		}
	}
	for _, uri := range otherURIs {
		rels["dc:replaces"] = mergeAppend(rels["dc:replaces"], uri)
	}
	for _, b := range back {
		item, pred, old := b.item, b.pred, b.old
		if err := s.patchItem(item, func(d map[string]any) {
			rel := mergeRelationMap(d["relations"])
			var out []string
			for _, obj := range rel[pred] {
				if obj == old {
					obj = masterURI
				}
				out = mergeAppend(out, obj)
			}
			rel[pred] = out
			d["relations"] = mergeRelationJSON(rel)
		}); err != nil {
			return err
		}
	}
	if err := s.EditItem(master, func(d map[string]any) error {
		for name, val := range fields {
			d[name] = val
		}
		d["tags"] = mergeTagList(tags)
		d["relations"] = mergeRelationJSON(rels)
		return nil
	}); err != nil {
		return err
	}
	return s.TrashItems(others)
}

func mergeAppend(list []string, s string) []string {
	if s == "" {
		return list
	}
	for _, v := range list {
		if v == s {
			return list
		}
	}
	return append(list, s)
}

func mergeWithout(list []string, drop map[string]bool) []string {
	out := list[:0]
	for _, v := range list {
		if !drop[v] {
			out = append(out, v)
		}
	}
	return out
}

func mergeTagSet(v any) map[string]any {
	out := map[string]any{}
	for _, t := range anyList(v) {
		m, ok := t.(map[string]any)
		if !ok {
			continue
		}
		name := itemdata.String(m["tag"])
		if name == "" {
			continue
		}
		out[name] = m["type"]
	}
	return out
}

func mergeTagList(m map[string]any) []any {
	names := make([]string, 0, len(m))
	for n := range m {
		names = append(names, n)
	}
	sort.Strings(names)
	out := make([]any, 0, len(names))
	for _, n := range names {
		entry := map[string]any{"tag": n}
		if v, ok := m[n]; ok && v != nil {
			entry["type"] = v
		}
		out = append(out, entry)
	}
	return out
}

func mergeRelationMap(v any) map[string][]string {
	out := map[string][]string{}
	m, ok := v.(map[string]any)
	if !ok {
		return out
	}
	for k, val := range m {
		switch x := val.(type) {
		case string:
			out[k] = mergeAppend(out[k], x)
		case []any:
			for _, e := range x {
				out[k] = mergeAppend(out[k], itemdata.String(e))
			}
		case []string:
			for _, e := range x {
				out[k] = mergeAppend(out[k], e)
			}
		default:
			out[k] = mergeAppend(out[k], itemdata.String(val))
		}
	}
	return out
}

func mergeRelationJSON(m map[string][]string) map[string]any {
	out := make(map[string]any, len(m))
	for k, vals := range m {
		switch len(vals) {
		case 0:
		case 1:
			out[k] = vals[0]
		default:
			list := make([]any, len(vals))
			for i, v := range vals {
				list[i] = v
			}
			out[k] = list
		}
	}
	return out
}
