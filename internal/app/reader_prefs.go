//go:build mygo_v0_pending

package app

import "gotero/internal/nreader"

func (r *nativeReader) readerPref(key, def string) string {
	if r.opts.Pref == nil {
		return def
	}
	return r.opts.Pref(key, def)
}

func (r *nativeReader) textSelectionAnnotationType() string {
	if r.readerPref(prefReaderTextAnnotMode, "highlight") == "underline" {
		return nreader.TypeUnderline
	}
	return nreader.TypeHighlight
}

func (r *nativeReader) setTextSelectionAnnotationType(kind string) {
	if r.opts.PrefSet == nil {
		return
	}
	if kind != nreader.TypeUnderline {
		kind = nreader.TypeHighlight
	}
	_ = r.opts.PrefSet(prefReaderTextAnnotMode, kind)
}

func (r *nativeReader) autoDisableToolFor(key string) bool {
	if r.opts.Pref == nil {
		return false
	}
	return r.opts.Pref(key, "true") != "false"
}
