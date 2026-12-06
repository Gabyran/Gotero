package pdf2zh

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const maxDiskCacheEntries = 50000

type diskCachePayload struct {
	Translations map[string]string      `json:"tr,omitempty"`
	Layouts      map[string][]LayoutBox `json:"dl,omitempty"`
}

// diskCache provides fast persistent caching for both translated text segments
// and DocLayout-YOLO page detections under <datadir>/cache/pdf2zh/cache.json.
type diskCache struct {
	mu    sync.RWMutex
	path  string
	dirty bool
	data  diskCachePayload
}

func openDiskCache(dataDir string) *diskCache {
	if strings.TrimSpace(dataDir) == "" {
		return nil
	}
	p := filepath.Join(filepath.Clean(dataDir), "cache", "pdf2zh", "cache.json")
	dc := &diskCache{
		path: p,
		data: diskCachePayload{
			Translations: map[string]string{},
			Layouts:      map[string][]LayoutBox{},
		},
	}
	if b, err := os.ReadFile(p); err == nil && len(b) > 0 {
		var loaded diskCachePayload
		if json.Unmarshal(b, &loaded) == nil {
			if loaded.Translations != nil {
				dc.data.Translations = loaded.Translations
			}
			if loaded.Layouts != nil {
				dc.data.Layouts = loaded.Layouts
			}
		}
	}
	return dc
}

func trCacheKey(text, from, to string, terms []TermEntry) string {
	h := sha256.New()
	h.Write([]byte(from))
	h.Write([]byte{0})
	h.Write([]byte(to))
	h.Write([]byte{0})
	h.Write([]byte(text))
	for _, t := range terms {
		h.Write([]byte{1})
		h.Write([]byte(t.Src))
		h.Write([]byte{2})
		h.Write([]byte(t.Dst))
	}
	return hex.EncodeToString(h.Sum(nil))[:24]
}

func layoutCacheKey(pdfPath string, pageIdx int) string {
	fi, err := os.Stat(pdfPath)
	if err != nil {
		return ""
	}
	raw := fmt.Sprintf("%s|%d|%d|%d", filepath.Clean(pdfPath), fi.Size(), fi.ModTime().UnixNano(), pageIdx)
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])[:24]
}

func (c *diskCache) GetTranslation(key string) (string, bool) {
	if c == nil || key == "" {
		return "", false
	}
	c.mu.RLock()
	v, ok := c.data.Translations[key]
	c.mu.RUnlock()
	return v, ok
}

func (c *diskCache) PutTranslation(key, val string) {
	if c == nil || key == "" || val == "" {
		return
	}
	c.mu.Lock()
	if len(c.data.Translations) > maxDiskCacheEntries {
		// Evict oldest half roughly by resetting to keep memory/disk bounded.
		c.data.Translations = map[string]string{}
	}
	c.data.Translations[key] = val
	c.dirty = true
	c.mu.Unlock()
}

func (c *diskCache) GetLayout(key string) ([]LayoutBox, bool) {
	if c == nil || key == "" {
		return nil, false
	}
	c.mu.RLock()
	v, ok := c.data.Layouts[key]
	c.mu.RUnlock()
	return v, ok
}

func (c *diskCache) PutLayout(key string, boxes []LayoutBox) {
	if c == nil || key == "" {
		return
	}
	c.mu.Lock()
	if len(c.data.Layouts) > 5000 {
		c.data.Layouts = map[string][]LayoutBox{}
	}
	c.data.Layouts[key] = append([]LayoutBox(nil), boxes...)
	c.dirty = true
	c.mu.Unlock()
}

func (c *diskCache) Save() {
	if c == nil {
		return
	}
	c.mu.Lock()
	if !c.dirty {
		c.mu.Unlock()
		return
	}
	b, err := json.Marshal(c.data)
	c.dirty = false
	c.mu.Unlock()
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(c.path), 0o755); err != nil {
		return
	}
	_ = writeFileAtomic(c.path, b)
}
