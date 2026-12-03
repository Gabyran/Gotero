package xpi

import (
	"testing"

	"gotero/internal/i18n"
)

func TestPluginLocaleFollowsI18n(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)

	p := openL10nPlugin(t, map[string]string{
		"locale/zh-CN/messages.ftl": "greeting = 你好\n",
		"locale/en-US/messages.ftl": "greeting = Hello\n",
	})

	i18n.SetLocale(i18n.ZhCN)
	if got, _ := p.l10n("greeting", nil); got != "你好" {
		t.Fatalf("zh-CN l10n = %q, want 你好", got)
	}

	i18n.SetLocale(i18n.EnUS)
	if got, _ := p.l10n("greeting", nil); got != "Hello" {
		t.Fatalf("en-US l10n = %q, want Hello", got)
	}

	// Fresh plugin loaded under en-US sees Zotero.locale == "en-US".
	pEn := startLoopPlugin(t)
	if got := evalString(t, pEn, `Zotero.locale + "|" + window.navigator.language`); got != "en-US|en-US" {
		t.Fatalf("plugin locale = %q, want en-US|en-US", got)
	}
}
