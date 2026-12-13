package app

import (
	"context"
	"errors"
	"strings"

	"gotero/internal/bilingual"
	"gotero/internal/langtr"
	"gotero/internal/pdf2zh"
)

const trCachedServiceLabel = "译文缓存"

func (a *App) sharedTrCache() *pdf2zh.SharedCache {
	if a == nil || strings.TrimSpace(a.dir) == "" {
		return nil
	}
	a.langtr.mu.Lock()
	if a.langtr.sharedCache != nil && a.langtr.sharedDir == a.dir {
		sc := a.langtr.sharedCache
		a.langtr.mu.Unlock()
		return sc
	}
	dir := a.dir
	a.langtr.mu.Unlock()

	sc := pdf2zh.OpenSharedCache(dir)
	a.langtr.mu.Lock()
	if a.langtr.sharedCache == nil || a.langtr.sharedDir != dir {
		a.langtr.sharedCache = sc
		a.langtr.sharedDir = dir
	} else {
		sc = a.langtr.sharedCache
	}
	a.langtr.mu.Unlock()
	return sc
}

func (a *App) clearSharedTrCache() {
	if a == nil {
		return
	}
	if sc := a.sharedTrCache(); sc != nil {
		sc.ClearTranslations()
	}
	a.trReset()
}

func (a *App) trTranslateForDoc(docKey string) trFunc {
	return func(ctx context.Context, text string, next bool) (trResult, error) {
		return a.trTranslateWithDoc(ctx, docKey, text, next)
	}
}

func (a *App) trTranslateWithDoc(ctx context.Context, docKey, text string, next bool) (trResult, error) {
	if strings.TrimSpace(text) == "" {
		return trResult{}, errors.New(tr("没有可翻译的文字"))
	}
	target := trDefaultTo
	if a != nil && a.st != nil {
		target = a.trTarget()
	}
	if !next {
		if res, ok := a.lookupSharedTranslation(docKey, text, target); ok {
			return res, nil
		}
	}
	res, err := a.trTranslateTermAware(ctx, text, next)
	if err != nil {
		return res, err
	}
	if strings.TrimSpace(res.Text) != "" {
		a.storeSharedTranslation(text, target, res.Text)
	}
	return res, nil
}

func trNormLangCode(lang string) string {
	s := strings.ToLower(strings.TrimSpace(lang))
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

func trCacheCandidates(text string) []string {
	cleaned := langtr.Clean(text)
	normCleaned := pdf2zh.NormalizeCacheText(cleaned)
	normRaw := pdf2zh.NormalizeCacheText(text)
	out := make([]string, 0, 3)
	add := func(s string) {
		if s == "" {
			return
		}
		for _, prev := range out {
			if prev == s {
				return
			}
		}
		out = append(out, s)
	}
	add(normCleaned)
	add(normRaw)
	add(strings.TrimSpace(cleaned))
	return out
}

func trDetectSourceLang(text string) string {
	d := bilingual.Detect(text)
	if d == "" || d == "latin" {
		return ""
	}
	return d
}

func (a *App) loadDocBilingualEntries(docKey, target string) map[string]bilingual.Entry {
	if a == nil || docKey == "" {
		return nil
	}
	store := a.biStore()
	if store.Dir == "" {
		return nil
	}
	targets := []string{target}
	if bt := a.biTarget(); bt != "" && bt != target && trNormLangCode(bt) == trNormLangCode(target) {
		targets = append(targets, bt)
	}
	var merged map[string]bilingual.Entry
	for _, tgt := range targets {
		entries, err := store.Load(docKey, tgt)
		if err != nil || len(entries) == 0 {
			continue
		}
		if merged == nil {
			merged = entries
			continue
		}
		for k, v := range entries {
			if cur, ok := merged[k]; !ok || v.At > cur.At {
				merged[k] = v
			}
		}
	}
	return merged
}

func (a *App) lookupSharedTranslation(docKey, text, target string) (trResult, bool) {
	if a == nil {
		return trResult{}, false
	}
	sc := a.sharedTrCache()
	var (
		docLoaded  bool
		docEntries map[string]bilingual.Entry
	)
	lookupOne := func(seg string) (string, bool) {
		cands := trCacheCandidates(seg)
		if len(cands) == 0 {
			return "", false
		}
		if sc != nil {
			for _, c := range cands {
				if got, ok := sc.GetTranslation(c, target); ok && strings.TrimSpace(got) != "" {
					return strings.TrimSpace(got), true
				}
			}
		}
		if docKey != "" {
			if !docLoaded {
				docLoaded = true
				docEntries = a.loadDocBilingualEntries(docKey, target)
			}
			if len(docEntries) > 0 {
				for _, c := range cands {
					for _, kind := range []bilingual.UnitKind{bilingual.UnitText, bilingual.UnitHeading} {
						if e, ok := docEntries[bilingual.KeyOf(kind, c)]; ok && !e.Off && strings.TrimSpace(e.Text) != "" {
							trimmed := strings.TrimSpace(e.Text)
							if sc != nil {
								sc.PutTranslation(c, target, trimmed)
								sc.Save()
							}
							return trimmed, true
						}
					}
				}
			}
		}
		return "", false
	}

	if got, ok := lookupOne(text); ok {
		return trResult{
			Text:     got,
			Detected: trDetectSourceLang(text),
			Service:  trCachedServiceLabel,
		}, true
	}

	cleaned := langtr.Clean(text)
	for _, sep := range []string{"\n\n", "\n"} {
		if !strings.Contains(cleaned, sep) {
			continue
		}
		rawParts := strings.Split(cleaned, sep)
		parts := make([]string, 0, len(rawParts))
		for _, p := range rawParts {
			if t := strings.TrimSpace(p); t != "" {
				parts = append(parts, t)
			}
		}
		if len(parts) <= 1 {
			continue
		}
		out := make([]string, 0, len(parts))
		allHit := true
		for _, p := range parts {
			got, ok := lookupOne(p)
			if !ok {
				allHit = false
				break
			}
			out = append(out, got)
		}
		if allHit {
			return trResult{
				Text:     strings.Join(out, "\n\n"),
				Detected: trDetectSourceLang(text),
				Service:  trCachedServiceLabel,
			}, true
		}
	}
	return trResult{}, false
}

func (a *App) storeSharedTranslation(text, target, translated string) {
	sc := a.sharedTrCache()
	if sc == nil || strings.TrimSpace(translated) == "" {
		return
	}
	key := pdf2zh.NormalizeCacheText(langtr.Clean(text))
	if key == "" {
		key = pdf2zh.NormalizeCacheText(text)
	}
	if key == "" {
		return
	}
	sc.PutTranslation(key, target, translated)
	sc.Save()
}
