package xpi

import (
	"encoding/json"

	"github.com/dop251/goja"
)

func init() {
	registerHostModule(func(p *Plugin, h *goja.Object) {
		h.Set("l10nText", func(id string, args goja.Value) string {
			var attrs map[string]any
			if args != nil && !goja.IsUndefined(args) && !goja.IsNull(args) {
				if m, ok := args.Export().(map[string]any); ok {
					attrs = m
				}
			}
			value, extra := p.l10n(id, attrs)
			if label, ok := extra["label"]; ok && label != "" {
				value = label
			}
			return value
		})
		h.Set("notify", func(text string) {
			p.UI().Notify(p.Name(), text)
		})
		h.Set("alert", func(title, text string) {
			p.UI().Alert(p.Name(), title, text)
		})
		h.Set("confirm", func(title, text string) bool {
			return p.UI().Confirm(p.Name(), title, text)
		})
		h.Set("prompt", func(title, text, value string) string {
			out, ok := p.UI().Prompt(p.Name(), title, text, value)
			raw, err := json.Marshal(map[string]any{"ok": ok, "value": out})
			if err != nil {
				return ""
			}
			return string(raw)
		})
		h.Set("openURL", func(url string) {
			p.UI().OpenURL(url)
		})
		h.Set("showFile", func(path string) {
			p.UI().ShowFile(path)
		})
	})
}
