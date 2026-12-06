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
	"unicode"
)

const maxDiskCacheEntries = 50000

type diskCachePayload struct {
	Translations     map[string]string      `json:"tr,omitempty"`
	NormTranslations map[string]string      `json:"ntr,omitempty"`
	Layouts          map[string][]LayoutBox `json:"dl,omitempty"`
}

// diskCache provides fast persistent caching for both translated text segments
// (exact & normalized cross-mode) and DocLayout-YOLO page detections under
// <datadir>/cache/pdf2zh/cache.json.
type diskCache struct {
	mu    sync.RWMutex
	path  string
	dirty bool
	data  diskCachePayload
}

// SharedCache exposes cross-mode normalized translation caching so Gotero's
// immersive bilingual reader and full-PDF export reuse translated paragraphs
// without spending duplicate tokens.
type SharedCache struct {
	dc *diskCache
}

// OpenSharedCache opens the persistent cross-mode translation cache under dataDir.
func OpenSharedCache(dataDir string) *SharedCache {
	dc := openDiskCache(dataDir)
	if dc == nil {
		return nil
	}
	return &SharedCache{dc: dc}
}

func (sc *SharedCache) GetTranslation(text, to string) (string, bool) {
	if sc == nil || sc.dc == nil {
		return "", false
	}
	return sc.dc.GetNormTranslation(text, to)
}

func (sc *SharedCache) PutTranslation(text, to, val string) {
	if sc == nil || sc.dc == nil {
		return
	}
	sc.dc.PutNormTranslation(text, to, val)
}

func (sc *SharedCache) ClearTranslations() {
	if sc == nil || sc.dc == nil {
		return
	}
	sc.dc.ClearTranslations()
	sc.dc.Save()
}

func (sc *SharedCache) Save() {
	if sc == nil || sc.dc == nil {
		return
	}
	sc.dc.Save()
}

// NormalizeCacheText canonicalizes whitespace and soft hyphens so paragraph
// translations match cleanly between pdfreflow (immersive bilingual) and
// pdf2zh (layout-preserving PDF export).
func NormalizeCacheText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	inSpace := false
	for _, r := range s {
		if r == '\u00ad' {
			continue
		}
		if unicode.IsSpace(r) {
			if b.Len() > 0 {
				inSpace = true
			}
			continue
		}
		if inSpace {
			b.WriteByte(' ')
			inSpace = false
		}
		b.WriteRune(r)
	}
	return b.String()
}

func normTargetLang(to string) string {
	s := strings.ToLower(strings.TrimSpace(to))
	s = strings.ReplaceAll(s, "_", "-")
	if s == "" {
		return "zh-cn"
	}
	return s
}

func normTrCacheKey(text, to string) string {
	norm := NormalizeCacheText(text)
	if norm == "" {
		return ""
	}
	h := sha256.New()
	h.Write([]byte(normTargetLang(to)))
	h.Write([]byte{0})
	h.Write([]byte(norm))
	return hex.EncodeToString(h.Sum(nil))[:24]
}

func openDiskCache(dataDir string) *diskCache {
	if strings.TrimSpace(dataDir) == "" {
		return nil
	}
	p := filepath.Join(filepath.Clean(dataDir), "cache", "pdf2zh", "cache.json")
	dc := &diskCache{
		path: p,
		data: diskCachePayload{
			Translations:     map[string]string{},
			NormTranslations: map[string]string{},
			Layouts:          map[string][]LayoutBox{},
		},
	}
	if b, err := os.ReadFile(p); err == nil && len(b) > 0 {
		var loaded diskCachePayload
		if json.Unmarshal(b, &loaded) == nil {
			if loaded.Translations != nil {
				dc.data.Translations = loaded.Translations
			}
			if loaded.NormTranslations != nil {
				dc.data.NormTranslations = loaded.NormTranslations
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

func (c *diskCache) GetNormTranslation(text, to string) (string, bool) {
	if c == nil {
		return "", false
	}
	key := normTrCacheKey(text, to)
	if key == "" {
		return "", false
	}
	c.mu.RLock()
	v, ok := c.data.NormTranslations[key]
	c.mu.RUnlock()
	return v, ok
}

func (c *diskCache) PutNormTranslation(text, to, val string) {
	if c == nil || strings.TrimSpace(val) == "" {
		return
	}
	key := normTrCacheKey(text, to)
	if key == "" {
		return
	}
	c.mu.Lock()
	if len(c.data.NormTranslations) > maxDiskCacheEntries {
		c.data.NormTranslations = map[string]string{}
	}
	c.data.NormTranslations[key] = strings.TrimSpace(val)
	c.dirty = true
	c.mu.Unlock()
}

func (c *diskCache) ClearTranslations() {
	if c == nil {
		return
	}
	c.mu.Lock()
	if len(c.data.Translations) > 0 || len(c.data.NormTranslations) > 0 {
		c.data.Translations = map[string]string{}
		c.data.NormTranslations = map[string]string{}
		c.dirty = true
	}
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
