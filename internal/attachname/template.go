package attachname

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"gotero/internal/connector"
)

const DefaultTemplate = `{{ firstCreator suffix=" - " }}{{ year suffix=" - " }}{{ title truncate="100" }}`

var (
	tagRE   = regexp.MustCompile(`^\s*([A-Za-z][\w-]*)\s*(.*?)\s*$`)
	argRE   = regexp.MustCompile(`([A-Za-z][\w-]*)\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	condRE  = regexp.MustCompile(`^\s*(?:"([^"]*)"|'([^']*)'|([A-Za-z][\w-]*))\s*(?:(==|!=)\s*(?:"([^"]*)"|'([^']*)'|([A-Za-z][\w-]*)))?\s*$`)
	identRE = regexp.MustCompile(`^[A-Za-z][\w-]*$`)
)

type Template struct {
	nodes []tmplNode
}

type tmplNode struct {
	text     string
	name     string
	args     map[string]string
	branches []tmplBranch
	isVar    bool
	isIf     bool
}

type tmplBranch struct {
	cond  *tmplCond
	nodes []tmplNode
}

type tmplCond struct {
	left, right tmplOperand
	op          string
}

type tmplOperand struct {
	lit   string
	ident string
}

type tmplFrame struct {
	node     tmplNode
	sawElse  bool
	parent   *[]tmplNode
	branches []tmplBranch
}

func Parse(src string) (*Template, error) {
	var root []tmplNode
	cur := &root
	var stack []*tmplFrame
	rest := src
	for rest != "" {
		open := strings.Index(rest, "{{")
		if open < 0 {
			*cur = append(*cur, tmplNode{text: rest})
			break
		}
		if open > 0 {
			*cur = append(*cur, tmplNode{text: rest[:open]})
		}
		end := strings.Index(rest[open:], "}}")
		if end < 0 {
			return nil, errors.New("模板里的 {{ 没有闭合")
		}
		body := rest[open+2 : open+end]
		rest = rest[open+end+2:]
		if strings.Contains(body, "{{") {
			return nil, errors.New("模板里的 {{ 没有闭合")
		}
		m := tagRE.FindStringSubmatch(body)
		if m == nil {
			return nil, fmt.Errorf("无法识别 {{%s}}", body)
		}
		word, tail := m[1], m[2]
		switch word {
		case "if":
			c, err := parseCond(tail)
			if err != nil {
				return nil, err
			}
			f := &tmplFrame{parent: cur, branches: []tmplBranch{{cond: c}}}
			stack = append(stack, f)
			cur = &f.branches[0].nodes
		case "elseif", "else":
			if len(stack) == 0 {
				return nil, fmt.Errorf("{{ %s }} 前面没有 {{ if }}", word)
			}
			f := stack[len(stack)-1]
			if f.sawElse {
				return nil, fmt.Errorf("{{ else }} 之后不能再有 {{ %s }}", word)
			}
			var c *tmplCond
			if word == "elseif" {
				var err error
				if c, err = parseCond(tail); err != nil {
					return nil, err
				}
			} else {
				if strings.TrimSpace(tail) != "" {
					return nil, errors.New("{{ else }} 不带条件")
				}
				f.sawElse = true
			}
			f.branches = append(f.branches, tmplBranch{cond: c})
			cur = &f.branches[len(f.branches)-1].nodes
		case "endif":
			if len(stack) == 0 {
				return nil, errors.New("{{ endif }} 前面没有 {{ if }}")
			}
			f := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			cur = f.parent
			*cur = append(*cur, tmplNode{isIf: true, branches: f.branches})
		default:
			args := map[string]string{}
			left := argRE.ReplaceAllStringFunc(tail, func(s string) string {
				a := argRE.FindStringSubmatch(s)
				v := a[2]
				if v == "" {
					v = a[3]
				}
				args[normKey(a[1])] = v
				return ""
			})
			if strings.TrimSpace(left) != "" {
				return nil, fmt.Errorf("{{ %s }} 的参数写法不对：%s", word, strings.TrimSpace(left))
			}
			*cur = append(*cur, tmplNode{isVar: true, name: camel(word), args: args})
		}
	}
	if len(stack) > 0 {
		return nil, errors.New("{{ if }} 缺少 {{ endif }}")
	}
	return &Template{nodes: root}, nil
}

func parseCond(s string) (*tmplCond, error) {
	m := condRE.FindStringSubmatch(s)
	if m == nil || (m[1] == "" && m[2] == "" && m[3] == "") {
		return nil, fmt.Errorf("条件写法不对：%s", strings.TrimSpace(s))
	}
	c := &tmplCond{op: m[4]}
	c.left = operand(m[1], m[2], m[3])
	if c.op != "" {
		c.right = operand(m[5], m[6], m[7])
	}
	return c, nil
}

func operand(dq, sq, id string) tmplOperand {
	if id != "" && identRE.MatchString(id) {
		return tmplOperand{ident: camel(id)}
	}
	if dq != "" {
		return tmplOperand{lit: dq}
	}
	return tmplOperand{lit: sq}
}

func camel(s string) string {
	parts := strings.Split(s, "-")
	for i := 1; i < len(parts); i++ {
		if parts[i] != "" {
			r, n := utf8.DecodeRuneInString(parts[i])
			parts[i] = string(unicode.ToUpper(r)) + parts[i][n:]
		}
	}
	return strings.Join(parts, "")
}

func normKey(s string) string {
	return strings.ToLower(strings.ReplaceAll(s, "-", ""))
}

func (t *Template) Execute(data connector.ItemData) string {
	var b strings.Builder
	execNodes(&b, t.nodes, data)
	return b.String()
}

func execNodes(b *strings.Builder, nodes []tmplNode, data connector.ItemData) {
	for _, n := range nodes {
		switch {
		case n.isVar:
			b.WriteString(value(data, n.name, n.args))
		case n.isIf:
			for _, br := range n.branches {
				if br.cond == nil || br.cond.eval(data) {
					execNodes(b, br.nodes, data)
					break
				}
			}
		default:
			b.WriteString(n.text)
		}
	}
}

func (c *tmplCond) eval(data connector.ItemData) bool {
	l := c.left.eval(data)
	switch c.op {
	case "==":
		return l == c.right.eval(data)
	case "!=":
		return l != c.right.eval(data)
	}
	return l != ""
}

func (o tmplOperand) eval(data connector.ItemData) string {
	if o.ident != "" {
		return value(data, o.ident, nil)
	}
	return o.lit
}

func value(data connector.ItemData, name string, args map[string]string) string {
	var v string
	switch name {
	case "firstCreator":
		v = FirstCreator(data.ItemType, data.Creators)
	case "year":
		v = Year(data.Field("date"))
	case "itemType":
		v = data.ItemType
	case "authors":
		v = creatorList(data, "author", args)
	case "editors":
		v = creatorList(data, "editor", args)
	case "creators":
		v = creatorList(data, "", args)
	default:
		v = data.Field(name)
	}
	return common(v, args)
}

func creatorList(data connector.ItemData, role string, args map[string]string) string {
	if role == "author" {
		role = primaryRole(data.ItemType)
	}
	limit, _ := strconv.Atoi(args["max"])
	join, ok := args["join"]
	if !ok {
		join = ", "
	}
	sep, ok := args["namepartseparator"]
	if !ok {
		sep = " "
	}
	with, ok := args["initializewith"]
	if !ok {
		with = "."
	}
	style := args["name"]
	if style == "" {
		style = "family"
	}
	init := args["initialize"]
	var out []string
	for _, c := range data.Creators {
		if role != "" && c.CreatorType != role && !(c.CreatorType == "" && role == "author") {
			continue
		}
		family, given := strings.TrimSpace(c.LastName), strings.TrimSpace(c.FirstName)
		if c.Name != "" {
			family, given = strings.TrimSpace(c.Name), ""
		}
		if init == "full" || init == "family" {
			family = initial(family, with)
		}
		if init == "full" || init == "given" {
			given = initial(given, with)
		}
		var parts []string
		switch style {
		case "given":
			parts = []string{given}
		case "family-given":
			parts = []string{family, given}
		case "given-family", "full":
			parts = []string{given, family}
		default:
			parts = []string{family}
		}
		var keep []string
		for _, p := range parts {
			if p != "" {
				keep = append(keep, p)
			}
		}
		if len(keep) == 0 {
			continue
		}
		out = append(out, strings.Join(keep, sep))
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return strings.Join(out, join)
}

func initial(s, with string) string {
	r, _ := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError {
		return ""
	}
	return string(unicode.ToUpper(r)) + with
}

func common(v string, args map[string]string) string {
	if v == "" {
		return ""
	}
	if n, err := strconv.Atoi(args["truncate"]); err == nil && n > 0 && utf8.RuneCountInString(v) > n {
		v = string([]rune(v)[:n])
	}
	v = strings.TrimSpace(v)
	if from := args["replacefrom"]; from != "" {
		opts := args["regexopts"]
		if _, ok := args["regexopts"]; !ok {
			opts = "i"
		}
		flags := ""
		if strings.Contains(opts, "i") {
			flags = "(?i)"
		}
		if re, err := regexp.Compile(flags + from); err == nil {
			if strings.Contains(opts, "g") {
				v = re.ReplaceAllLiteralString(v, args["replaceto"])
			} else if loc := re.FindStringIndex(v); loc != nil {
				v = v[:loc[0]] + args["replaceto"] + v[loc[1]:]
			}
		}
	}
	switch args["case"] {
	case "upper":
		v = strings.ToUpper(v)
	case "lower":
		v = strings.ToLower(v)
	case "sentence":
		r, n := utf8.DecodeRuneInString(v)
		v = string(unicode.ToUpper(r)) + strings.ToLower(v[n:])
	case "title":
		words := strings.Fields(v)
		for i, w := range words {
			r, n := utf8.DecodeRuneInString(w)
			words[i] = string(unicode.ToUpper(r)) + w[n:]
		}
		v = strings.Join(words, " ")
	case "hyphen":
		v = strings.Join(strings.Fields(strings.ToLower(v)), "-")
	case "snake":
		v = strings.Join(strings.Fields(strings.ToLower(v)), "_")
	case "camel":
		words := strings.Fields(strings.ToLower(v))
		for i := 1; i < len(words); i++ {
			r, n := utf8.DecodeRuneInString(words[i])
			words[i] = string(unicode.ToUpper(r)) + words[i][n:]
		}
		v = strings.Join(words, "")
	}
	prefix, suffix := args["prefix"], args["suffix"]
	if prefix == "/" || prefix == `\` {
		prefix = ""
	}
	if suffix == "/" || suffix == `\` {
		suffix = ""
	}
	if prefix != "" && !strings.HasPrefix(v, prefix) {
		v = prefix + v
	}
	if suffix != "" && !strings.HasSuffix(v, suffix) {
		v += suffix
	}
	return v
}

func Format(tmpl string, data connector.ItemData) (string, error) {
	t, err := Parse(tmpl)
	if err != nil {
		return "", err
	}
	out := strings.TrimSpace(t.Execute(data))
	out = strings.TrimSpace(strings.TrimSuffix(out, " -"))
	return Valid(out), nil
}

func RenameWith(tmpl string, data connector.ItemData, current string) string {
	base, err := Format(tmpl, data)
	if err != nil {
		base, _ = Format(DefaultTemplate, data)
	}
	ext := filepath.Ext(current)
	if base == "_" {
		return current
	}
	limit := 240 - len(ext)
	for len(base) > limit {
		r := []rune(base)
		base = string(r[:len(r)-1])
	}
	return strings.TrimSpace(base) + ext
}
