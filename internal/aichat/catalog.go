package aichat

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

var catalogPaths = func() []string {
	home, _ := os.UserHomeDir()
	var out []string
	if x := os.Getenv("XDG_CACHE_HOME"); x != "" {
		out = append(out, filepath.Join(x, "magpie", "models.json"))
	}
	return append(out, filepath.Join(home, ".cache", "magpie", "models.json"), filepath.Join(home, ".cache", "opencode", "models.json"))
}

var (
	catMu      sync.Mutex
	catState   int
	catWindows map[string]int
	catWaiters []func()
)

type mdCatalogModel struct {
	Limit struct {
		Context int `json:"context"`
		Input   int `json:"input"`
	} `json:"limit"`
}

func loadCatalog() map[string]int {
	for _, p := range catalogPaths() {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var m map[string]struct {
			Models map[string]mdCatalogModel `json:"models"`
		}
		if json.Unmarshal(b, &m) != nil || len(m) == 0 {
			continue
		}
		sizes := map[string]map[int]int{}
		for _, pv := range m {
			for id, x := range pv.Models {
				w := x.Limit.Input
				if w <= 0 {
					w = x.Limit.Context
				}
				if w <= 0 {
					continue
				}
				b := bareModelID(id)
				if sizes[b] == nil {
					sizes[b] = map[int]int{}
				}
				sizes[b][w]++
			}
		}
		out := make(map[string]int, len(sizes))
		for id, by := range sizes {
			best, n := 0, 0
			for w, c := range by {
				if c > n || c == n && w < best {
					best, n = w, c
				}
			}
			out[id] = best
		}
		return out
	}
	return map[string]int{}
}

func bareModelID(id string) string {
	id = strings.ToLower(strings.TrimSpace(id))
	if i := strings.LastIndexByte(id, '/'); i >= 0 {
		id = id[i+1:]
	}
	return id
}

func ContextOf(model string, onLoad func()) int {
	catMu.Lock()
	switch catState {
	case 0:
		catState = 1
		if onLoad != nil {
			catWaiters = append(catWaiters, onLoad)
		}
		catMu.Unlock()
		go func() {
			w := loadCatalog()
			catMu.Lock()
			catWindows, catState = w, 2
			ws := catWaiters
			catWaiters = nil
			catMu.Unlock()
			for _, f := range ws {
				f()
			}
		}()
		return 0
	case 1:
		if onLoad != nil {
			catWaiters = append(catWaiters, onLoad)
		}
		catMu.Unlock()
		return 0
	}
	w := catWindows
	catMu.Unlock()
	b := bareModelID(model)
	if n, ok := w[b]; ok {
		return n
	}
	if i := strings.IndexAny(b, "(:"); i > 0 {
		return w[b[:i]]
	}
	return 0
}
