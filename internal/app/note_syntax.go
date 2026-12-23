package app

import (
	"strings"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type syntaxPalette struct {
	keyword s.Color
	str     s.Color
	comment s.Color
	number  s.Color
	builtin s.Color
}

func codeSyntaxPalette(dark bool) syntaxPalette {
	if dark {
		return syntaxPalette{
			keyword: s.Hex("#c792ea"),
			str:     s.Hex("#a5d6a7"),
			comment: s.Hex("#7f8c98"),
			number:  s.Hex("#f78c6c"),
			builtin: s.Hex("#82aaff"),
		}
	}
	return syntaxPalette{
		keyword: s.Hex("#7c3aed"),
		str:     s.Hex("#15803d"),
		comment: s.Hex("#6b7280"),
		number:  s.Hex("#c2410c"),
		builtin: s.Hex("#1d4ed8"),
	}
}

var (
	kwGo = map[string]bool{
		"break": true, "case": true, "chan": true, "const": true, "continue": true,
		"default": true, "defer": true, "else": true, "fallthrough": true, "for": true,
		"func": true, "go": true, "goto": true, "if": true, "import": true,
		"interface": true, "map": true, "package": true, "range": true, "return": true,
		"select": true, "struct": true, "switch": true, "type": true, "var": true,
		"true": true, "false": true, "nil": true,
	}
	kwPython = map[string]bool{
		"and": true, "as": true, "assert": true, "async": true, "await": true,
		"break": true, "class": true, "continue": true, "def": true, "del": true,
		"elif": true, "else": true, "except": true, "finally": true, "for": true,
		"from": true, "global": true, "if": true, "import": true, "in": true,
		"is": true, "lambda": true, "nonlocal": true, "not": true, "or": true,
		"pass": true, "raise": true, "return": true, "try": true, "while": true,
		"with": true, "yield": true, "True": true, "False": true, "None": true,
	}
	kwJS = map[string]bool{
		"async": true, "await": true, "break": true, "case": true, "catch": true,
		"class": true, "const": true, "continue": true, "default": true, "delete": true,
		"do": true, "else": true, "enum": true, "export": true, "extends": true,
		"finally": true, "for": true, "from": true, "function": true, "if": true,
		"implements": true, "import": true, "in": true, "instanceof": true, "interface": true,
		"let": true, "new": true, "of": true, "return": true, "static": true,
		"super": true, "switch": true, "this": true, "throw": true, "try": true,
		"type": true, "typeof": true, "var": true, "void": true, "while": true,
		"yield": true, "true": true, "false": true, "null": true, "undefined": true,
	}
	kwCStyle = map[string]bool{
		"auto": true, "bool": true, "break": true, "case": true, "catch": true,
		"char": true, "class": true, "const": true, "continue": true, "default": true,
		"do": true, "double": true, "else": true, "enum": true, "extern": true,
		"final": true, "float": true, "fn": true, "for": true, "if": true,
		"impl": true, "import": true, "in": true, "int": true, "interface": true,
		"let": true, "long": true, "match": true, "mod": true, "mut": true,
		"namespace": true, "new": true, "private": true, "protected": true, "pub": true,
		"public": true, "return": true, "short": true, "signed": true, "sizeof": true,
		"static": true, "struct": true, "super": true, "switch": true, "template": true,
		"this": true, "throw": true, "trait": true, "try": true, "typedef": true,
		"unsigned": true, "use": true, "using": true, "virtual": true, "void": true,
		"where": true, "while": true, "true": true, "false": true, "null": true, "nullptr": true,
	}
	kwSQL = map[string]bool{
		"SELECT": true, "FROM": true, "WHERE": true, "INSERT": true, "INTO": true,
		"VALUES": true, "UPDATE": true, "SET": true, "DELETE": true, "CREATE": true,
		"TABLE": true, "DROP": true, "ALTER": true, "INDEX": true, "JOIN": true,
		"LEFT": true, "RIGHT": true, "INNER": true, "OUTER": true, "ON": true,
		"GROUP": true, "BY": true, "ORDER": true, "ASC": true, "DESC": true,
		"LIMIT": true, "OFFSET": true, "HAVING": true, "AS": true, "AND": true,
		"OR": true, "NOT": true, "IN": true, "IS": true, "NULL": true,
		"DISTINCT": true, "UNION": true, "ALL": true, "CASE": true, "WHEN": true,
		"THEN": true, "ELSE": true, "END": true, "PRIMARY": true, "KEY": true,
		"WITH": true, "TRUE": true, "FALSE": true,
	}
	kwShell = map[string]bool{
		"if": true, "then": true, "else": true, "elif": true, "fi": true,
		"for": true, "in": true, "do": true, "done": true, "while": true,
		"case": true, "esac": true, "function": true, "local": true, "export": true,
		"return": true, "exit": true, "echo": true, "cd": true, "set": true,
	}
	kwJSON = map[string]bool{
		"true": true, "false": true, "null": true,
	}
	builtinTypes = map[string]bool{
		"int": true, "int8": true, "int16": true, "int32": true, "int64": true,
		"uint": true, "uint8": true, "uint16": true, "uint32": true, "uint64": true,
		"float32": true, "float64": true, "string": true, "bool": true, "byte": true,
		"rune": true, "error": true, "any": true, "len": true, "cap": true, "make": true,
		"append": true, "print": true, "range": true, "list": true, "dict": true, "set": true,
		"tuple": true, "str": true, "float": true, "self": true, "Vec": true, "Option": true,
		"Result": true, "String": true, "Promise": true, "Array": true, "Object": true,
	}
)

func langKeywords(lang string) (map[string]bool, bool) {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "go", "golang":
		return kwGo, false
	case "py", "python", "python3":
		return kwPython, false
	case "js", "javascript", "jsx", "ts", "typescript", "tsx":
		return kwJS, false
	case "sql", "sqlite", "postgres", "postgresql", "mysql":
		return kwSQL, true
	case "sh", "bash", "zsh", "shell":
		return kwShell, false
	case "json", "jsonc":
		return kwJSON, false
	case "c", "cpp", "c++", "cc", "h", "hpp", "java", "rs", "rust", "cs", "csharp", "swift", "kotlin":
		return kwCStyle, false
	default:
		return nil, false
	}
}

func isKeywordForLang(word, lang string) bool {
	if kw, upper := langKeywords(lang); kw != nil {
		if upper {
			return kw[strings.ToUpper(word)]
		}
		return kw[word]
	}
	return kwGo[word] || kwPython[word] || kwJS[word] || kwSQL[strings.ToUpper(word)]
}

func langLineComment(lang string) (hash, slash, dash, pct bool) {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "py", "python", "python3", "sh", "bash", "zsh", "shell", "yaml", "yml", "toml", "r", "ruby":
		return true, false, false, false
	case "sql", "sqlite", "postgres", "postgresql", "mysql", "lua":
		return false, false, true, false
	case "tex", "latex":
		return false, false, false, true
	case "json":
		return false, false, false, false
	case "":
		return true, true, true, false
	default:
		return false, true, false, false
	}
}

func highlightCodeLine(line, lang string, dark bool) []ui.Span {
	if line == "" {
		return nil
	}
	pal := codeSyntaxPalette(dark)
	isJSON := strings.EqualFold(strings.TrimSpace(lang), "json")
	isLatex := strings.EqualFold(strings.TrimSpace(lang), "latex") || strings.EqualFold(strings.TrimSpace(lang), "tex")
	hashC, slashC, dashC, pctC := langLineComment(lang)

	var out []ui.Span
	appendSpan := func(text string, attr s.Attr) {
		if text == "" {
			return
		}
		if n := len(out); n > 0 && out[n-1].Style == attr {
			out[n-1].Text += text
			return
		}
		out = append(out, ui.Span{Text: text, Style: attr})
	}

	n := len(line)
	i := 0
	for i < n {
		ch := line[i]
		if slashC && ch == '/' && i+1 < n && line[i+1] == '/' {
			appendSpan(line[i:], s.TextColor(pal.comment))
			break
		}
		if slashC && ch == '/' && i+1 < n && line[i+1] == '*' {
			end := strings.Index(line[i+2:], "*/")
			if end < 0 {
				appendSpan(line[i:], s.TextColor(pal.comment))
				break
			}
			appendSpan(line[i:i+2+end+2], s.TextColor(pal.comment))
			i += 2 + end + 2
			continue
		}
		if hashC && ch == '#' {
			appendSpan(line[i:], s.TextColor(pal.comment))
			break
		}
		if dashC && ch == '-' && i+1 < n && line[i+1] == '-' {
			appendSpan(line[i:], s.TextColor(pal.comment))
			break
		}
		if pctC && ch == '%' {
			appendSpan(line[i:], s.TextColor(pal.comment))
			break
		}
		if isLatex && ch == '\\' && i+1 < n && ((line[i+1] >= 'a' && line[i+1] <= 'z') || (line[i+1] >= 'A' && line[i+1] <= 'Z')) {
			j := i + 1
			for j < n && ((line[j] >= 'a' && line[j] <= 'z') || (line[j] >= 'A' && line[j] <= 'Z')) {
				j++
			}
			appendSpan(line[i:j], s.TextColor(pal.keyword))
			i = j
			continue
		}
		if ch == '"' || ch == '\'' || ch == '`' {
			quote := ch
			j := i + 1
			for j < n {
				if line[j] == '\\' && quote != '`' && j+1 < n {
					j += 2
					continue
				}
				if line[j] == quote {
					j++
					break
				}
				j++
			}
			col := pal.str
			if isJSON && quote == '"' {
				k := j
				for k < n && (line[k] == ' ' || line[k] == '\t') {
					k++
				}
				if k < n && line[k] == ':' {
					col = pal.builtin
				}
			}
			appendSpan(line[i:j], s.TextColor(col))
			i = j
			continue
		}
		if ch >= '0' && ch <= '9' && (i == 0 || !isIdentByte(line[i-1])) {
			j := i + 1
			for j < n && (isIdentByte(line[j]) || line[j] == '.') {
				j++
			}
			appendSpan(line[i:j], s.TextColor(pal.number))
			i = j
			continue
		}
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_' {
			j := i + 1
			for j < n && isIdentByte(line[j]) {
				j++
			}
			word := line[i:j]
			switch {
			case isKeywordForLang(word, lang):
				appendSpan(word, s.TextColor(pal.keyword))
			case builtinTypes[word]:
				appendSpan(word, s.TextColor(pal.builtin))
			default:
				appendSpan(word, s.Attr{})
			}
			i = j
			continue
		}
		if ch < 0x80 {
			appendSpan(line[i:i+1], s.Attr{})
			i++
			continue
		}
		r := rune(ch)
		_ = r
		j := i + 1
		for j < n && line[j] >= 0x80 && (line[j]&0xc0) == 0x80 {
			j++
		}
		appendSpan(line[i:j], s.Attr{})
		i = j
	}
	return out
}

func isIdentByte(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_'
}

func applyCodeSpans(spans []ui.Span, lang string, dark bool) []ui.Span {
	if len(spans) == 0 {
		return spans
	}
	var raw strings.Builder
	for _, sp := range spans {
		raw.WriteString(sp.Text)
	}
	line := raw.String()
	if strings.TrimFunc(line, unicode.IsSpace) == "" {
		return spans
	}
	colored := highlightCodeLine(line, lang, dark)
	if len(colored) == 0 {
		return spans
	}
	baseStyle := spans[0].Style
	for i := range colored {
		if colored[i].Style == (s.Attr{}) {
			colored[i].Style = baseStyle
		} else {
			colored[i].Style = s.Of(baseStyle, colored[i].Style)
		}
	}
	return colored
}
