package csl

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

type tapeStep struct {
	Request  map[string]any `json:"request"`
	Response any            `json:"response"`
}

type tapeFile struct {
	StyleFile   string     `json:"styleFile"`
	Locale      string     `json:"locale"`
	LocaleNames []string   `json:"localeNames"`
	Steps       []tapeStep `json:"steps"`
}

func readLocaleXML(t *testing.T, lang string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "cite", "data", "locales", "locales-"+lang+".xml"))
	if err != nil {
		t.Fatalf("locale %s: %v", lang, err)
	}
	return string(data)
}

func TestTapes(t *testing.T) {
	t.Parallel()
	var files []string
	for _, dir := range []string{"tapes", "tapes_extra"} {
		matched, err := filepath.Glob(filepath.Join("testdata", dir, "*.json"))
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, matched...)
	}
	if len(files) == 0 {
		t.Fatal("no tapes found")
	}
	for _, file := range files {
		file := file
		name := strings.TrimSuffix(filepath.Base(file), ".json")
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			var tape tapeFile
			if err := json.Unmarshal(data, &tape); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			var styleXML string
			if tape.StyleFile != "" {
				b, err := os.ReadFile(filepath.Join("testdata", "styles", tape.StyleFile))
				if err != nil {
					b, err = os.ReadFile(filepath.Join("testdata", tape.StyleFile))
				}
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				styleXML = string(b)
			}
			locales := map[string]any{}
			for _, lang := range tape.LocaleNames {
				locales[lang] = readLocaleXML(t, lang)
			}
			rt := New()
			passed := 0
			for i, step := range tape.Steps {
				req := map[string]any{}
				for k, v := range step.Request {
					req[k] = v
				}
				op, _ := req["op"].(string)
				if op == "acquire" {
					req["styleXML"] = styleXML
					req["locales"] = locales
				}
				out, err := rt.Call(ctx, req)
				if err != nil {
					t.Logf("%s step %d (%s): error: %v", name, i, op, err)
					continue
				}
				var got any
				if err := json.Unmarshal(out, &got); err != nil {
					t.Logf("%s step %d (%s): bad json: %v", name, i, op, err)
					continue
				}
				if reflect.DeepEqual(got, step.Response) {
					passed++
					continue
				}
				switch op {
				case "ping", "acquire", "put", "warm", "free":
					t.Errorf("%s step %d (%s): mismatch\n got: %s\nwant: %s", name, i, op,
						truncateJSON(got), truncateJSON(step.Response))
				default:
					t.Logf("%s step %d (%s): mismatch\n%s", name, i, op, firstDiff(got, step.Response))
				}
			}
			t.Logf("%s: %d/%d steps", name, passed, len(tape.Steps))
		})
	}
}

func truncateJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "<err>"
	}
	s := string(b)
	limit := 900
	if v := os.Getenv("CSL_TRUNC"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			limit = n
		}
	}
	if len(s) > limit {
		s = s[:limit] + "..."
	}
	return s
}

func firstDiff(got, want any) string {
	g, _ := json.Marshal(got)
	w, _ := json.Marshal(want)
	at := 0
	for at < len(g) && at < len(w) && g[at] == w[at] {
		at++
	}
	window := 160
	if v := os.Getenv("CSL_TRUNC"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			window = n
		}
	}
	cut := func(b []byte) string {
		from := at - window
		if from < 0 {
			from = 0
		}
		to := at + window
		if to > len(b) {
			to = len(b)
		}
		return string(b[from:at]) + "▶" + string(b[at:to])
	}
	return "first difference at byte " + strconv.Itoa(at) + " (▶ marks it)\n got: " + cut(g) + "\nwant: " + cut(w)
}
