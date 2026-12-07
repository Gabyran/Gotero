//go:build mygo_v0_pending

package app

import (
	"context"
	"crypto/rand"
	"strconv"
	"strings"
	"sync"

	"gotero/internal/cite"
	"gotero/internal/wordint"
)

const (
	wordLocalUserKeyPref = "integration.localUserKey"
	wordLocalUserKeyLen  = 8
	wordLocalUserKeyChar = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	wordDefaultStyleID   = "http://www.zotero.org/styles/china-national-standard-gb-t-7714-2015-numeric"
	wordFallbackStyleID  = "http://www.zotero.org/styles/apa"
	wordDefaultLocale    = "zh-CN"
)

var wordLocalUserKeyMu sync.Mutex

type wordLibrary struct{ a *App }

func (l *wordLibrary) ItemByID(ctx context.Context, id int64) (*wordint.Item, error) {
	lib, key, err := l.a.st.ItemLibrary(id)
	if err != nil {
		return nil, err
	}
	return l.a.wordItem(ctx, lib, key, id)
}

func (l *wordLibrary) ItemByURIs(ctx context.Context, uris []string) (*wordint.Item, error) {
	libs, err := l.a.st.Libraries(ctx)
	if err != nil {
		return nil, err
	}
	for _, uri := range uris {
		key := wordURIKey(uri)
		if key == "" {
			continue
		}
		for _, lib := range libs {
			id, err := l.a.st.ItemIDByKey(lib.ID, key)
			if err != nil {
				return nil, err
			}
			if id == 0 {
				continue
			}
			return l.a.wordItem(ctx, lib.ID, key, id)
		}
	}
	return nil, nil
}

func wordURIKey(uri string) string {
	const marker = "/items/"
	idx := strings.LastIndex(uri, marker)
	if idx < 0 {
		return ""
	}
	key := strings.Trim(uri[idx+len(marker):], "/")
	if key == "" || strings.Contains(key, "/") {
		return ""
	}
	return key
}

func (a *App) wordItem(ctx context.Context, lib int, key string, id int64) (*wordint.Item, error) {
	item, err := a.st.Item(ctx, lib, key)
	if err != nil {
		return nil, err
	}
	data, err := a.itemJSON(ctx, lib, item)
	if err != nil {
		return nil, err
	}
	conv, err := a.wordConverter(ctx)
	if err != nil {
		return nil, err
	}
	csl, err := conv.ItemToCSL(map[string]any(data))
	if err != nil {
		return nil, err
	}
	csl["id"] = strconv.FormatInt(id, 10)
	uri := "http://zotero.org/users/local/" + a.wordLocalUserKey() + "/items/" + key
	return &wordint.Item{ID: id, Key: key, URIs: []string{uri}, CSL: csl}, nil
}

func (a *App) wordConverter(ctx context.Context) (*cite.Converter, error) {
	locale := a.st.Pref(prefQuickCopyLang, wordDefaultLocale)
	if locale == "" {
		locale = wordDefaultLocale
	}
	conv, err := cite.NewConverter(locale)
	if err == nil {
		return conv, nil
	}
	return cite.NewConverter("en-US")
}

func (a *App) wordLocalUserKey() string {
	wordLocalUserKeyMu.Lock()
	defer wordLocalUserKeyMu.Unlock()
	if key := a.st.Pref(wordLocalUserKeyPref, ""); key != "" {
		return key
	}
	buf := make([]byte, wordLocalUserKeyLen)
	if _, err := rand.Read(buf); err != nil {
		return ""
	}
	for i, b := range buf {
		buf[i] = wordLocalUserKeyChar[int(b)%len(wordLocalUserKeyChar)]
	}
	key := string(buf)
	if err := a.st.SetPref(wordLocalUserKeyPref, key); err != nil {
		return ""
	}
	return key
}

func (a *App) wordDefaultStyle() (string, string) {
	ctx := context.Background()
	locale := a.st.Pref(prefQuickCopyLang, wordDefaultLocale)
	if locale == "" {
		locale = wordDefaultLocale
	}
	if style := a.wordStylePref(); style != "" {
		if _, err := a.st.Get(ctx, style); err == nil {
			return style, locale
		}
	}
	if _, err := a.st.Get(ctx, wordDefaultStyleID); err == nil {
		return wordDefaultStyleID, locale
	}
	if _, err := a.st.Get(ctx, wordFallbackStyleID); err == nil {
		return wordFallbackStyleID, locale
	}
	return wordFallbackStyleID, locale
}

func (a *App) wordStylePref() string {
	if raw := a.st.Pref(prefQuickCopy, ""); raw != "" {
		if parsed, err := cite.ParseQuickCopyFormat(raw); err == nil && parsed.Mode == "bibliography" && parsed.ID != "" {
			return parsed.ID
		}
	}
	return a.st.Pref("cite.style", "")
}
