package bibo

import (
	"context"
	"strconv"
	"strings"

	"gotero/internal/translate/native"
	"gotero/internal/translate/native/formats/rdfcore"
)

type exporter struct {
	store    *rdfcore.Store
	usedURIs map[string]bool
	userTags map[string]rdfcore.Term
	autoTags map[string]rdfcore.Term
}

func exportData(ctx context.Context, in native.ExportInput) (string, error) {
	e := &exporter{
		store:    rdfcore.NewStore(),
		usedURIs: map[string]bool{},
		userTags: map[string]rdfcore.Term{},
		autoTags: map[string]rdfcore.Term{},
	}
	e.store.AddNamespace("address", nsAddress)
	e.store.AddNamespace("bibo", nsBibo)
	e.store.AddNamespace("ctag", nsCtag)
	e.store.AddNamespace("dcterms", nsDCTerm)
	e.store.AddNamespace("doap", nsDoap)
	e.store.AddNamespace("foaf", nsFoaf)
	e.store.AddNamespace("link", nsLink)
	e.store.AddNamespace("po", nsPo)
	e.store.AddNamespace("rdf", nsRDF)
	e.store.AddNamespace("rel", nsRel)
	e.store.AddNamespace("res", nsRes)
	e.store.AddNamespace("sc", nsSc)
	e.store.AddNamespace("sioct", nsSioct)
	e.store.AddNamespace("z", nsZ)

	for i, raw := range in.Items {
		item := applyBases(raw)
		itemType := itemText(item, "itemType")
		if itemType == "note" {
			continue
		}
		itemID := itemText(item, "itemID")
		if itemID == "" {
			itemID = strconv.Itoa(i + 1)
		}
		item["itemID"] = itemID
		def, ok := types[itemType]
		if !ok {
			return "", errInvalidType
		}
		nodes := e.createNodes(item, def)
		for _, f := range legacyFields(item) {
			pair := fields[f.name]
			if pair == nil {
				if f.name == "note" || f.name == "mimeType" {
					continue
				}
				e.store.Add(nodes[itemNode], rdfcore.NewSym(nsZ+f.name), rdfcore.NewLit(f.value))
				continue
			}
			e.mapFieldFromItem(item, nodes, pair, f.value)
		}
		for _, rawCreator := range asList(item["creators"]) {
			creator, _ := rawCreator.(map[string]any)
			if creator == nil {
				continue
			}
			role := itemText(creator, "creatorType")
			if role == "" {
				role = "author"
			}
			e.mapCreatorFromItem(item, creator, nodes, role)
		}
		for _, rawTag := range asList(item["tags"]) {
			tag, _ := rawTag.(map[string]any)
			if tag == nil {
				continue
			}
			name := itemText(tag, "tag")
			if name == "" {
				name = itemText(tag, "name")
			}
			if name == "" {
				continue
			}
			collection := e.userTags
			if intValue(tag["type"]) != 0 {
				collection = e.autoTags
			}
			tagNode, ok := collection[name]
			if !ok {
				tagNode = e.store.NewBlank()
				tagType := nsCtag + "UserTag"
				if intValue(tag["type"]) != 0 {
					tagType = nsCtag + "AutoTag"
				}
				e.store.Add(tagNode, rdfcore.NewSym(nsRDF+"type"), rdfcore.NewSym(tagType))
				e.store.AddLiteral(tagNode, nsCtag+"label", name)
				collection[name] = tagNode
			}
			e.store.Add(nodes[userItem], rdfcore.NewSym(nsCtag+"tagged"), tagNode)
		}
		e.addNodeRelations(def, nodes)
	}
	return e.store.SerializeXML(), nil
}

type exportError string

func (e exportError) Error() string { return string(e) }

const errInvalidType = exportError("Export failed: Cannot read properties of undefined (reading '0')")

func (e *exporter) createNodes(item map[string]any, def *typeDef) map[int]rdfcore.Term {
	nodes := map[int]rdfcore.Term{}
	userURI := itemText(item, "uri")
	if userURI == "" {
		userURI = "#item_" + itemText(item, "itemID")
	}
	nodes[userItem] = rdfcore.NewSym(userURI)

	var itemTerm rdfcore.Term
	if url := itemText(item, "url"); url != "" {
		candidate := rdfcore.NewSym(url)
		if !e.usedURIs[candidate.Text()] {
			itemTerm = candidate
		}
	}
	if itemTerm == nil {
		if doi := itemText(item, "DOI"); doi != "" {
			candidate := rdfcore.NewSym("info:doi/" + doi)
			if !e.usedURIs[candidate.Text()] {
				itemTerm = candidate
			}
		}
	}
	if itemTerm == nil {
		if isbn := itemText(item, "ISBN"); isbn != "" {
			candidate := rdfcore.NewSym("urn:isbn:" + strings.Split(isbn, ",")[0])
			if !e.usedURIs[candidate.Text()] {
				itemTerm = candidate
			}
		}
	}
	if itemTerm == nil {
		itemTerm = e.store.NewBlank()
	}
	e.usedURIs[itemTerm.Text()] = true
	nodes[itemNode] = itemTerm

	e.store.Add(nodes[userItem], rdfcore.NewSym(nsRDF+"type"), rdfcore.NewSym(nsZ+"UserItem"))
	e.store.Add(nodes[userItem], rdfcore.NewSym(nsRes+"resource"), itemTerm)

	if def.cont != nil {
		nodes[contNode] = e.store.NewBlank()
	} else {
		nodes[contNode] = itemTerm
	}
	if def.sub != nil {
		nodes[subNode] = e.store.NewBlank()
	} else {
		nodes[subNode] = nodes[contNode]
	}
	nodes[itemSer] = e.store.NewBlank()
	if def.cont != nil {
		nodes[contSer] = e.store.NewBlank()
	} else {
		nodes[contSer] = nodes[itemSer]
	}
	if def.sub != nil {
		nodes[subSer] = e.store.NewBlank()
	} else {
		nodes[subSer] = nodes[contSer]
	}
	return nodes
}

func (e *exporter) mapFieldFromItem(item map[string]any, nodes map[int]rdfcore.Term, mapping *fieldMapping, value string) {
	if mapping.fromItem != nil {
		for _, triple := range mapping.fromItem(item) {
			subject := nodes[triple[0].(int)]
			object := triple[2].(string)
			if triple[3].(bool) {
				e.store.AddLiteral(subject, triple[1].(string), object)
			} else {
				e.store.Add(subject, rdfcore.NewSym(triple[1].(string)), rdfcore.NewSym(object))
			}
		}
		return
	}
	subject := nodes[mapping.domain]
	if !mapping.complex {
		e.store.AddLiteral(subject, mapping.predicate, value)
		return
	}
	blank := e.getBlankNode(subject, mapping.itemPredicate, mapping.blankPairs)
	if blank == nil {
		return
	}
	e.store.AddLiteral(blank, mapping.predicate, value)
}

func (e *exporter) mapCreatorFromItem(item map[string]any, creator map[string]any, nodes map[int]rdfcore.Term, role string) {
	creatorTypes := creatorTypesFor(itemText(item, "itemType"))
	isPrimary := len(creatorTypes) > 0 && creatorTypes[0] == role

	mapping, ok := creators[role]
	if !ok {
		if isPrimary && !contains(creatorTypes, "author") {
			mapping = creators["author"]
		} else {
			mapping = &creatorMapping{field: role, domain: itemNode, list: authorList, predicate: nsZ + role}
		}
	}

	creatorNode := e.store.NewBlank()
	firstName := itemText(creator, "firstName")
	lastName := itemText(creator, "lastName")
	singleField := false
	if name := itemText(creator, "name"); name != "" {
		lastName = name
		firstName = ""
		singleField = true
	}
	if intValue(creator["fieldMode"]) == 1 {
		singleField = true
	}
	if singleField {
		e.store.Add(creatorNode, rdfcore.NewSym(nsRDF+"type"), rdfcore.NewSym(nsFoaf+"Organization"))
		if lastName != "" {
			e.store.AddLiteral(creatorNode, nsFoaf+"name", lastName)
		}
	} else {
		e.store.Add(creatorNode, rdfcore.NewSym(nsRDF+"type"), rdfcore.NewSym(nsFoaf+"Person"))
		if firstName != "" {
			e.store.AddLiteral(creatorNode, nsFoaf+"givenName", firstName)
		}
		if lastName != "" {
			e.store.AddLiteral(creatorNode, nsFoaf+"surname", lastName)
		}
	}

	attachTo := nodes[mapping.domain]
	relation := mapping.predicate
	if mapping.complex {
		attachTo = e.getBlankNode(attachTo, mapping.itemPredicate, mapping.blankPairs)
		if attachTo == nil {
			return
		}
	}
	e.store.Add(attachTo, rdfcore.NewSym(relation), creatorNode)

	list := mapping.list
	if list == contributorList && isPrimary {
		list = authorList
	}
	var creatorList rdfcore.Term
	if statements := e.store.StatementsMatching(nodes[mapping.domain], creatorListPredicates[list], nil); len(statements) > 0 {
		creatorList = statements[0].Object
	} else {
		creatorList = e.store.NewBlank()
		e.store.NewContainerSeq(creatorList)
		e.store.Add(nodes[mapping.domain], rdfcore.NewSym(creatorListPredicates[list]), creatorList)
	}
	e.store.AddContainerElement(creatorList, creatorNode)
}

func (e *exporter) getBlankNode(attachTo rdfcore.Term, itemPredicate string, blankPairs []pair) rdfcore.Term {
	if attachTo == nil {
		return nil
	}
	for _, st := range e.store.StatementsMatching(attachTo, itemPredicate, nil) {
		ok := true
		for _, pr := range blankPairs {
			if len(e.store.StatementsMatching(st.Object, pr.pred, rdfcore.NewSym(pr.obj))) == 0 {
				ok = false
				break
			}
		}
		if ok {
			return st.Object
		}
	}
	blank := e.store.NewBlank()
	e.store.Add(attachTo, rdfcore.NewSym(itemPredicate), blank)
	for _, pr := range blankPairs {
		e.store.Add(blank, rdfcore.NewSym(pr.pred), rdfcore.NewSym(pr.obj))
	}
	return blank
}

func (e *exporter) addNodeRelations(def *typeDef, nodes map[int]rdfcore.Term) {
	for _, i := range []int{itemSer, subSer, contSer} {
		parent := nodes[i-3]
		if parent == nil || nodes[i] == nil {
			continue
		}
		if len(e.store.ArcsOut(nodes[i])) == 0 {
			continue
		}
		e.store.Add(nodes[i], rdfcore.NewSym(nsRDF+"type"), rdfcore.NewSym(nsBibo+"Series"))
		e.store.Add(parent, rdfcore.NewSym(nsDCTerm+"isPartOf"), nodes[i])
	}

	for _, i := range []int{itemNode, subNode, contNode} {
		if nodes[i] == nil {
			continue
		}
		var predicate string
		var pairs []pair
		if i == itemNode {
			predicate = nsRes + "resource"
			pairs = def.itemPairs
		} else {
			class := def.cont
			if i == subNode {
				class = def.sub
			}
			if class == nil {
				continue
			}
			if !class.alwaysAdd && len(e.store.ArcsOut(nodes[i])) == 0 {
				continue
			}
			predicate = class.predicate
			pairs = class.pairs
		}
		for _, pr := range pairs {
			e.store.Add(nodes[i], rdfcore.NewSym(pr.pred), rdfcore.NewSym(pr.obj))
		}
		for j := i - 1; j > userItem; j-- {
			if nodes[j] == nil {
				continue
			}
			if rdfcore.ResourceURI(e.store, nodes[j]) != rdfcore.ResourceURI(e.store, nodes[i]) {
				e.store.Add(nodes[j], rdfcore.NewSym(predicate), nodes[i])
				break
			}
		}
	}
}

func applyBases(item map[string]any) map[string]any {
	schema := native.Schema()
	itemType := itemText(item, "itemType")
	out := make(map[string]any, len(item)+4)
	for k, v := range item {
		out[k] = v
	}
	for _, name := range schema.Fields(itemType) {
		value, ok := item[name]
		if !ok {
			continue
		}
		if base := schema.BaseField(itemType, name); base != "" && base != name {
			out[base] = value
		}
	}
	if version, ok := item["versionNumber"]; ok {
		out["version"] = version
	}
	return out
}

type fieldValue struct {
	name  string
	value string
}

func legacyFields(item map[string]any) []fieldValue {
	schema := native.Schema()
	itemType := itemText(item, "itemType")
	var out []fieldValue
	seen := map[string]bool{}
	for _, name := range schema.Fields(itemType) {
		if _, ok := item[name]; !ok {
			continue
		}
		seen[name] = true
		value := itemText(item, name)
		if value == "" {
			continue
		}
		target := name
		if base := schema.BaseField(itemType, name); base != "" {
			target = base
		}
		if name == "versionNumber" {
			target = "version"
		}
		out = append(out, fieldValue{target, value})
	}
	if note := itemText(item, "note"); note != "" {
		out = append(out, fieldValue{"note", note})
	}
	return out
}

func asList(v any) []any {
	if list, ok := v.([]any); ok {
		return list
	}
	return nil
}

func intValue(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case int:
		return x
	case int64:
		return int(x)
	}
	return 0
}
