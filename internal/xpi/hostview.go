package xpi

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"regexp"
	"strings"
	"sync"

	"github.com/dop251/goja"
)

const (
	nsHTML = "http://www.w3.org/1999/xhtml"
	nsXUL  = "http://www.mozilla.org/keymaster/gatekeeper/there.is.only.xul"
	nsSVG  = "http://www.w3.org/2000/svg"
)

type domNode struct {
	Type     string            `json:"type"`
	Name     string            `json:"name,omitempty"`
	NS       string            `json:"ns,omitempty"`
	Attrs    map[string]string `json:"attrs,omitempty"`
	Text     string            `json:"text,omitempty"`
	Children []*domNode        `json:"children,omitempty"`
}

func init() {
	registerHostModule(func(p *Plugin, h *goja.Object) {
		h.Set("parseMarkup", func(markup string, hint string) string {
			return jsonText(map[string]any{"nodes": parseMarkupNodes(markup, hint, entityMap(p.arch))})
		})
		h.Set("parseXHTML", func(ref string) string {
			nodes, err := p.parseXHTMLNodes(ref)
			if err != nil {
				return jsonText(map[string]any{"error": err.Error(), "nodes": []*domNode{}})
			}
			return jsonText(map[string]any{"nodes": nodes})
		})
		h.Set("readSource", func(ref string) string {
			src, err := p.readSource(ref)
			if err != nil {
				return jsonText(map[string]any{"error": err.Error()})
			}
			return jsonText(map[string]any{"text": src})
		})
		h.Set("pluginName", func() string {
			return p.name
		})
		h.Set("viewChanged", func(id string) {
			touchView(id)
		})
	})
}

func jsonText(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return `{"error":"xpi: 序列化失败"}`
	}
	return string(b)
}

func nsNameOf(uri string) string {
	switch uri {
	case nsHTML:
		return "html"
	case nsXUL:
		return "xul"
	case nsSVG:
		return "svg"
	case "html", "xul", "svg":
		return uri
	}
	return ""
}

func parseMarkupNodes(src, hint string, entities map[string]string) []*domNode {
	if hint != "html" {
		hint = "xul"
	}
	src = strings.TrimPrefix(src, "\ufeff")
	dec := xml.NewDecoder(strings.NewReader(src))
	dec.Strict = false
	dec.Entity = mergedEntities(entities)
	if hint == "html" {
		dec.AutoClose = xml.HTMLAutoClose
	}

	root := &domNode{Type: "document"}
	type frame struct {
		node  *domNode
		defNS string
	}
	stack := []frame{{node: root}}
	top := func() frame { return stack[len(stack)-1] }

	add := func(n *domNode) {
		cur := top()
		cur.node.Children = append(cur.node.Children, n)
	}

	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			parent := top()
			defNS := parent.defNS
			for _, a := range t.Attr {
				if a.Name.Space == "" && a.Name.Local == "xmlns" {
					defNS = a.Value
				}
			}
			space := t.Name.Space
			nsName := ""
			prefix := ""
			switch {
			case space == "":
				nsName = nsNameOf(defNS)
				if nsName == "" {
					nsName = hint
				}
			case nsNameOf(space) != "":
				nsName = nsNameOf(space)
				if space != defNS {
					prefix = nsName
				}
			}
			name := t.Name.Local
			if prefix != "" {
				name = prefix + ":" + name
			}
			node := &domNode{Type: "element", Name: name, NS: nsName}
			for _, a := range t.Attr {
				if a.Name.Space == "xmlns" || a.Name.Local == "xmlns" {
					continue
				}
				key := a.Name.Local
				if a.Name.Space != "" {
					if pn := nsNameOf(a.Name.Space); pn != "" {
						key = pn + ":" + a.Name.Local
					}
				}
				if node.Attrs == nil {
					node.Attrs = map[string]string{}
				}
				node.Attrs[key] = a.Value
			}
			add(node)
			stack = append(stack, frame{node: node, defNS: defNS})
		case xml.EndElement:
			if len(stack) > 1 {
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			s := string(t)
			if s == "" {
				continue
			}
			add(&domNode{Type: "text", Text: s})
		case xml.Comment:
			add(&domNode{Type: "comment", Text: string(t)})
		}
	}
	return root.Children
}

func mergedEntities(extra map[string]string) map[string]string {
	out := make(map[string]string, len(xml.HTMLEntity)+len(extra))
	for k, v := range xml.HTMLEntity {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}

var entityCache sync.Map

var entityRe = regexp.MustCompile(`<!ENTITY\s+([A-Za-z_][\w.:-]*)\s+(?:"([^"]*)"|'([^']*)')`)

func entityMap(a *archive) map[string]string {
	if a == nil {
		return nil
	}
	if v, ok := entityCache.Load(a); ok {
		return v.(map[string]string)
	}
	out := map[string]string{}
	for _, name := range a.names() {
		if !strings.HasSuffix(strings.ToLower(name), ".dtd") {
			continue
		}
		src, ok := a.entry(name)
		if !ok {
			continue
		}
		for _, m := range entityRe.FindAllStringSubmatch(string(src), -1) {
			if _, ok := out[m[1]]; ok {
				continue
			}
			if m[2] != "" {
				out[m[1]] = m[2]
			} else {
				out[m[1]] = m[3]
			}
		}
	}
	entityCache.Store(a, out)
	return out
}

func (p *Plugin) parseXHTMLNodes(ref string) ([]*domNode, error) {
	src, err := p.readSource(ref)
	if err != nil {
		return nil, err
	}
	return parseMarkupNodes(src, "xul", entityMap(p.arch)), nil
}

func (p *Plugin) readSource(ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", fmt.Errorf("xpi: 空文件引用")
	}
	rel := ref
	if i := strings.Index(ref, "://"); i >= 0 {
		rest := ref[i+3:]
		if j := strings.Index(rest, "/"); j >= 0 {
			rel = rest[j+1:]
		} else {
			rel = ""
		}
	}
	rel = strings.TrimPrefix(rel, "/")
	candidates := []string{ref}
	if rel != "" {
		candidates = append(candidates,
			rel,
			p.rootURI+rel,
			"content/"+rel,
			p.rootURI+"content/"+rel,
			"chrome/content/"+rel,
			p.rootURI+"chrome/content/"+rel,
		)
	}
	for _, c := range candidates {
		if src, err := p.arch.read(c); err == nil {
			return src, nil
		}
	}
	return "", fmt.Errorf("xpi: 找不到文件 %s", ref)
}
