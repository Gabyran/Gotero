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

var diskCacheSaveMu sync.Mutex

type diskCachePayload struct {
	Translations     map[string]string      `json:"tr,omitempty"`
	NormTranslations map[string]string      `json:"ntr,omitempty"`
	Layouts          map[string][]LayoutBox `json:"dl,omitempty"`
}

func newDiskCachePayload() diskCachePayload {
	return diskCachePayload{
		Translations:     map[string]string{},
		NormTranslations: map[string]string{},
		Layouts:          map[string][]LayoutBox{},
	}
}

func loadDiskCachePayload(path string) (diskCachePayload, os.FileInfo, bool) {
	p := newDiskCachePayload()
	fi, err := os.Stat(path)
	if err != nil {
		return p, nil, false
	}
	b, err := os.ReadFile(path)
	if err != nil || len(b) == 0 {
		return p, fi, false
	}
	var loaded diskCachePayload
	if json.Unmarshal(b, &loaded) != nil {
		return p, fi, false
	}
	if loaded.Translations != nil {
		p.Translations = loaded.Translations
	}
	if loaded.NormTranslations != nil {
		p.NormTranslations = loaded.NormTranslations
	}
	if loaded.Layouts != nil {
		p.Layouts = loaded.Layouts
	}
	return p, fi, true
}

type diskCache struct {
	mu         sync.Mutex
	path       string
	dirty      bool
	clearedTr  bool
	data       diskCachePayload
	dirtyTr    map[string]string
	dirtyNorm  map[string]string
	dirtyLay   map[string][]LayoutBox
	loadedInfo os.FileInfo
}

type SharedCache struct {
	dc *diskCache
}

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

func NormalizeCacheText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	inSpace := false
	for _, r := range s {
		if r == '\u00ad' || r == '\u200b' || r == '\ufeff' {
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
	switch s {
	case "", "zh", "zh-cn", "zh-hans", "zh-sg", "cn", "chs", "zh-chs":
		return "zh-cn"
	case "zh-tw", "zh-hk", "zh-mo", "zh-hant", "cht", "zh-cht":
		return "zh-tw"
	case "en", "en-us", "en-gb", "eng":
		return "en"
	case "es", "es-es", "es-419", "spa":
		return "es"
	case "ja", "jp", "ja-jp", "jpn":
		return "ja"
	case "ko", "ko-kr", "kor":
		return "ko"
	case "fr", "fr-fr", "fra":
		return "fr"
	case "de", "de-de", "ger", "deu":
		return "de"
	case "ru", "ru-ru", "rus":
		return "ru"
	case "pt", "pt-br", "pt-pt", "por":
		return "pt"
	case "it", "it-it", "ita":
		return "it"
	case "ar", "ar-sa", "ara":
		return "ar"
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
	data, fi, _ := loadDiskCachePayload(p)
	return &diskCache{
		path:       p,
		data:       data,
		dirtyTr:    map[string]string{},
		dirtyNorm:  map[string]string{},
		dirtyLay:   map[string][]LayoutBox{},
		loadedInfo: fi,
	}
}

func (c *diskCache) applyDirtyLocked(dst *diskCachePayload) {
	if c.clearedTr {
		dst.Translations = map[string]string{}
		dst.NormTranslations = map[string]string{}
	}
	for k, v := range c.dirtyTr {
		if len(dst.Translations) > maxDiskCacheEntries {
			dst.Translations = map[string]string{}
		}
		dst.Translations[k] = v
	}
	for k, v := range c.dirtyNorm {
		if len(dst.NormTranslations) > maxDiskCacheEntries {
			dst.NormTranslations = map[string]string{}
		}
		dst.NormTranslations[k] = v
	}
	for k, v := range c.dirtyLay {
		if len(dst.Layouts) > 5000 {
			dst.Layouts = map[string][]LayoutBox{}
		}
		dst.Layouts[k] = append([]LayoutBox(nil), v...)
	}
}

func sameDiskFile(a, b os.FileInfo) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

func (c *diskCache) reloadIfChangedLocked() {
	fi, err := os.Stat(c.path)
	if err != nil {
		if c.loadedInfo != nil {
			c.loadedInfo = nil
			fresh := newDiskCachePayload()
			c.applyDirtyLocked(&fresh)
			c.data = fresh
		}
		return
	}
	if sameDiskFile(c.loadedInfo, fi) {
		return
	}
	loaded, loadedFI, ok := loadDiskCachePayload(c.path)
	if !ok {
		return
	}
	c.applyDirtyLocked(&loaded)
	c.data = loaded
	c.loadedInfo = loadedFI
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
	c.mu.Lock()
	c.reloadIfChangedLocked()
	v, ok := c.data.Translations[key]
	c.mu.Unlock()
	return v, ok
}

func (c *diskCache) PutTranslation(key, val string) {
	if c == nil || key == "" || val == "" {
		return
	}
	c.mu.Lock()
	if len(c.data.Translations) > maxDiskCacheEntries {
		c.data.Translations = map[string]string{}
	}
	c.data.Translations[key] = val
	c.dirtyTr[key] = val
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
	c.mu.Lock()
	c.reloadIfChangedLocked()
	v, ok := c.data.NormTranslations[key]
	c.mu.Unlock()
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
	trimmed := strings.TrimSpace(val)
	c.mu.Lock()
	if len(c.data.NormTranslations) > maxDiskCacheEntries {
		c.data.NormTranslations = map[string]string{}
	}
	c.data.NormTranslations[key] = trimmed
	c.dirtyNorm[key] = trimmed
	c.dirty = true
	c.mu.Unlock()
}

func (c *diskCache) ClearTranslations() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.data.Translations = map[string]string{}
	c.data.NormTranslations = map[string]string{}
	c.dirtyTr = map[string]string{}
	c.dirtyNorm = map[string]string{}
	c.clearedTr = true
	c.dirty = true
	c.mu.Unlock()
}

func (c *diskCache) GetLayout(key string) ([]LayoutBox, bool) {
	if c == nil || key == "" {
		return nil, false
	}
	c.mu.Lock()
	c.reloadIfChangedLocked()
	v, ok := c.data.Layouts[key]
	c.mu.Unlock()
	return v, ok
}

func (c *diskCache) PutLayout(key string, boxes []LayoutBox) {
	if c == nil || key == "" {
		return
	}
	cp := append([]LayoutBox(nil), boxes...)
	c.mu.Lock()
	if len(c.data.Layouts) > 5000 {
		c.data.Layouts = map[string][]LayoutBox{}
	}
	c.data.Layouts[key] = cp
	c.dirtyLay[key] = cp
	c.dirty = true
	c.mu.Unlock()
}

func (c *diskCache) Save() {
	if c == nil {
		return
	}
	diskCacheSaveMu.Lock()
	defer diskCacheSaveMu.Unlock()
	c.mu.Lock()
	if !c.dirty && !c.clearedTr {
		c.mu.Unlock()
		return
	}
	merged, _, _ := loadDiskCachePayload(c.path)
	c.applyDirtyLocked(&merged)
	b, err := json.Marshal(merged)
	if err != nil {
		c.mu.Unlock()
		return
	}
	if err := os.MkdirAll(filepath.Dir(c.path), 0o755); err != nil {
		c.mu.Unlock()
		return
	}
	if err := writeFileAtomic(c.path, b); err != nil {
		c.mu.Unlock()
		return
	}
	c.data = merged
	c.dirty = false
	c.clearedTr = false
	c.dirtyTr = map[string]string{}
	c.dirtyNorm = map[string]string{}
	c.dirtyLay = map[string][]LayoutBox{}
	if fi, err := os.Stat(c.path); err == nil {
		c.loadedInfo = fi
	}
	c.mu.Unlock()
}
