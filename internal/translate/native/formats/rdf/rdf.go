package rdf

import (
	"context"
	"strconv"
	"strings"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
	"gotero/internal/translate/native/formats/rdfcore"
)

const (
	ID       = "5e3ad958-ac79-463d-812b-a86a9235c28f"
	Label    = "RDF"
	Target   = "rdf"
	Priority = 100
)

const (
	nsRDF      = rdfcore.RDFNS
	nsBib      = "http://purl.org/net/biblio#"
	nsBibo     = "http://purl.org/ontology/bibo/"
	nsDC10     = "http://purl.org/dc/elements/1.0/"
	nsDC       = "http://purl.org/dc/elements/1.1/"
	nsDCTerm   = "http://purl.org/dc/terms/"
	nsPrism    = "http://prismstandard.org/namespaces/1.2/basic/"
	nsPrism20  = "http://prismstandard.org/namespaces/basic/2.0/"
	nsPrism21  = "http://prismstandard.org/namespaces/basic/2.1/"
	nsFoaf     = "http://xmlns.com/foaf/0.1/"
	nsVcard    = "http://nwalsh.com/rdf/vCard#"
	nsVcard2   = "http://www.w3.org/2006/vcard/ns#"
	nsLink     = "http://purl.org/rss/1.0/modules/link/"
	nsZ        = "http://www.zotero.org/namespaces/export#"
	nsEprints  = "http://purl.org/eprint/terms/"
	nsOG       = "http://ogp.me/ns#"
	nsArticle  = "http://ogp.me/ns/article#"
	nsBook     = "http://ogp.me/ns/book#"
	nsMusic    = "http://ogp.me/ns/music#"
	nsVideo    = "http://ogp.me/ns/video#"
	nsSchema   = "http://schema.org/"
	nsCodemeta = "https://codemeta.github.io/terms/"
)

var callNumberTypes = []string{nsDCTerm + "LCC", nsDCTerm + "DDC", nsDCTerm + "UDC"}

func init() {
	native.Register(native.Format{
		ID:       ID,
		Label:    Label,
		Target:   Target,
		Priority: Priority,
		Detect:   detectImport,
		Import:   importData,
	})
}

func detectImport(text string) bool {
	store := rdfcore.NewStore()
	if err := store.ParseXML([]byte(text)); err != nil {
		return false
	}
	return len(store.SubjectList()) > 0
}

func importData(ctx context.Context, in native.ImportInput) (*native.ImportOutput, error) {
	store := rdfcore.NewStore()
	if err := store.ParseXML([]byte(in.Text)); err != nil {
		return nil, err
	}
	p := &importer{store: store}
	out := &native.ImportOutput{Items: []translate.Item{}}

	nodes := p.getNodes()
	collections := []rdfcore.Term{}
	keys := map[string]string{}
	for _, node := range nodes {
		if typ := p.nodeType(node); typ != "" {
			if (typ == nsZ+"Attachment" || typ == nsBib+"Memo") && p.isPart(node) {
				continue
			}
			if typ == nsBib+"Collection" || typ == nsZ+"Collection" {
				collections = append(collections, node)
				continue
			}
		}
		newItem := map[string]any{
			"creators": []any{},
			"tags":     []any{},
			"notes":    []any{},
		}
		if !p.importItem(newItem, node) {
			continue
		}
		id := rdfcore.ResourceURI(store, node)
		items, atts := native.APIJSONWithAttachments(newItem)
		if len(items) > 0 {
			if key, ok := items[0]["key"].(string); ok && id != "" {
				keys[id] = key
			}
		}
		out.Items = append(out.Items, items...)
		out.Attachments = append(out.Attachments, atts...)
	}

	for _, node := range collections {
		if len(p.store.ArcsIn(node)) > 0 {
			continue
		}
		if c, ok := p.processCollection(node, keys); ok {
			out.Collections = append(out.Collections, c)
		}
	}
	return out, nil
}

type importer struct {
	store *rdfcore.Store
}

func (p *importer) nodeType(node rdfcore.Term) string {
	targets := p.store.Targets(node, nsRDF+"type")
	if len(targets) == 0 {
		return ""
	}
	return rdfcore.ResourceURI(p.store, targets[0])
}

func (p *importer) targets(node rdfcore.Term, props ...string) []rdfcore.Term {
	if node == nil {
		return nil
	}
	var out []rdfcore.Term
	for _, prop := range props {
		out = append(out, p.store.Targets(node, prop)...)
	}
	return out
}

func (p *importer) first(nodes []rdfcore.Term, props []string) []rdfcore.Term {
	for _, node := range nodes {
		if node == nil {
			continue
		}
		for _, prop := range props {
			if found := p.store.Targets(node, prop); len(found) > 0 {
				return found
			}
		}
	}
	return nil
}

func (p *importer) firstString(nodes []rdfcore.Term, props []string) string {
	found := p.first(nodes, props)
	if len(found) == 0 {
		return ""
	}
	return rdfcore.ResourceURI(p.store, found[0])
}

func (p *importer) getNodes() []rdfcore.Term {
	var good []rdfcore.Term
	for _, node := range p.store.SubjectList() {
		if len(p.store.Sources(nsDCTerm+"isPartOf", node)) > 0 ||
			len(p.store.Sources(nsBib+"presentedAt", node)) > 0 ||
			len(p.store.Sources(nsLink+"link", node)) > 0 ||
			len(p.store.Sources(nsDCTerm+"creator", node)) > 0 {
			continue
		}
		typ := p.nodeType(node)
		if (typ == nsZ+"Attachment" || typ == nsBib+"Memo") && p.isPart(node) {
			continue
		}
		good = append(good, node)
	}
	return good
}

func (p *importer) isPart(node rdfcore.Term) bool {
	for _, arc := range p.store.ArcsIn(node) {
		switch arc {
		case nsDC + "relation", nsDC10 + "relation", nsDCTerm + "relation", nsDCTerm + "hasPart":
		default:
			return true
		}
	}
	return false
}

func (p *importer) processCollection(node rdfcore.Term, keys map[string]string) (translate.Collection, bool) {
	c := translate.Collection{}
	c.Name = p.firstString([]rdfcore.Term{node}, []string{nsDC + "title", nsDC10 + "title", nsDCTerm + "title"})
	children := p.first([]rdfcore.Term{node}, []string{nsDCTerm + "hasPart"})
	for _, child := range children {
		typ := p.nodeType(child)
		if typ == nsBib+"Collection" || typ == nsZ+"Collection" {
			if sub, ok := p.processCollection(child, keys); ok {
				c.Children = append(c.Children, sub)
			}
			continue
		}
		if p.isPart(child) {
			continue
		}
		id := rdfcore.ResourceURI(p.store, child)
		if key, ok := keys[id]; ok {
			c.Items = append(c.Items, key)
		}
	}
	return c, true
}

func parseIntPrefix(s string) (int, bool) {
	s = strings.TrimLeft(s, " \t\n\r\f\v")
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	start := i
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == start {
		return 0, false
	}
	n, err := strconv.Atoi(s[:i])
	return n, err == nil
}

func isNumericPrefix(s string) bool {
	_, ok := parseIntPrefix(s)
	return ok
}

func itemTypeExists(name string) bool {
	return native.Schema().Type(name) != nil
}

func fieldValidForType(field, itemType string) bool {
	return native.Schema().ValidField(itemType, field)
}

func creatorsForType(itemType string) []string {
	if itemType == "attachment" || itemType == "note" {
		return nil
	}
	return native.Schema().CreatorTypes(itemType)
}
