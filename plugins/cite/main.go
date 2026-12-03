package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      *int64          `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type item struct {
	ID       int64             `json:"id"`
	Key      string            `json:"key"`
	Type     string            `json:"type"`
	Title    string            `json:"title"`
	Date     string            `json:"date"`
	Creators []creator         `json:"creators"`
	Fields   map[string]string `json:"fields"`
	Tags     []string          `json:"tags"`
}

type creator struct {
	First string `json:"first"`
	Last  string `json:"last"`
	Mode  int    `json:"mode"`
	Role  string `json:"role"`
}

func main() {
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	out := bufio.NewWriter(os.Stdout)
	defer out.Flush()
	for in.Scan() {
		line := in.Bytes()
		if len(line) == 0 {
			continue
		}
		var req request
		if err := json.Unmarshal(line, &req); err != nil {
			continue
		}
		switch req.Method {
		case "initialize":
			reply(out, req.ID, map[string]any{"name": "cite", "protocol": 1})
		case "command/run":
			var params struct {
				Command  string         `json:"command"`
				Item     item           `json:"item"`
				Settings map[string]any `json:"settings"`
			}
			json.Unmarshal(req.Params, &params)
			reply(out, req.ID, map[string]any{"text": format(params.Item, params.Settings)})
		case "shutdown":
			reply(out, req.ID, map[string]any{"ok": true})
			return
		}
	}
}

func reply(w *bufio.Writer, id *int64, result any) {
	data, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
	w.Write(data)
	w.WriteByte('\n')
	w.Flush()
}

func year(date string) string {
	for i := 0; i+3 < len(date)+1 && i+4 <= len(date); i++ {
		chunk := date[i : i+4]
		n := 0
		for _, r := range chunk {
			if r >= '0' && r <= '9' {
				n++
			}
		}
		if n == 4 {
			return chunk
		}
	}
	if len(date) >= 4 {
		return date[:4]
	}
	return "n.d."
}

func authorList(cs []creator) string {
	names := make([]string, 0, len(cs))
	for _, c := range cs {
		if c.Role != "" && c.Role != "author" {
			continue
		}
		if c.Mode == 1 || c.First == "" {
			names = append(names, c.Last)
		} else {
			names = append(names, c.Last+", "+c.First)
		}
	}
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	case 2:
		return names[0] + " & " + names[1]
	}
	return strings.Join(names[:len(names)-1], ", ") + " & " + names[len(names)-1]
}

func format(it item, settings map[string]any) string {
	style := "author-date"
	if v, ok := settings["style"].(string); ok && v != "" {
		style = v
	}
	authors := authorList(it.Creators)
	y := year(it.Date)
	title := it.Title
	if title == "" {
		title = "(untitled)"
	}
	container := it.Fields["publicationTitle"]
	if container == "" {
		container = it.Fields["bookTitle"]
	}
	publisher := it.Fields["publisher"]
	place := it.Fields["place"]
	pages := it.Fields["pages"]
	doi := it.Fields["DOI"]
	url := it.Fields["url"]

	var b strings.Builder
	join := func(parts ...string) {
		for _, p := range parts {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			if b.Len() > 0 {
				b.WriteString(" ")
			}
			b.WriteString(p)
			if !strings.HasSuffix(p, ".") && !strings.HasSuffix(p, "?") && !strings.HasSuffix(p, "!") {
				b.WriteString(".")
			}
		}
	}
	switch style {
	case "note":
		b.WriteString(strings.TrimSpace(authors + "."))
		if b.Len() > 0 {
			b.WriteString(" ")
		}
		fmt.Fprintf(&b, "%s, ", title)
		if container != "" {
			b.WriteString(container)
			if it.Fields["volume"] != "" {
				fmt.Fprintf(&b, " %s", it.Fields["volume"])
			}
			if pages != "" {
				fmt.Fprintf(&b, ": %s", pages)
			}
			b.WriteString(", ")
		}
		b.WriteString(y)
		b.WriteString(".")
	default:
		join(authors, "("+y+").", title)
		if container != "" {
			join(container)
		}
		if place != "" || publisher != "" {
			join(strings.TrimSpace(place + ": " + publisher))
		}
		if pages != "" {
			join("pp. " + pages)
		}
	}
	if doi != "" {
		fmt.Fprintf(&b, " https://doi.org/%s", doi)
	} else if url != "" {
		fmt.Fprintf(&b, " %s", url)
	}
	return strings.TrimSpace(b.String())
}
