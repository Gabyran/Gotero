package importer

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gotero/internal/note"
)

type ReceiptRoute string

const (
	RouteBuiltin ReceiptRoute = "builtin"
	RouteXPI     ReceiptRoute = "xpi"
	RouteSkip    ReceiptRoute = "skip"
)

type PluginReceipt struct {
	ID      string
	Name    string
	Family  string
	Route   ReceiptRoute
	Reason  string
	Carried []string
	Dropped []string
	Notes   []string
}

const (
	familyTranslate   = "translate"
	familyEthereal    = "ethereal"
	familyEasyScholar = "easyscholar"
	familyRename      = "rename"
	familyBBT         = "bbt"
	familyMCP         = "mcp"
	familyOCR         = "ocr"
	familyLLM         = "llm"
	familyAddons      = "addons"
	familyNotes       = "notes"
	familyGPT         = "gpt"
)

type receiptBits struct {
	dropped []string
	notes   []string
}

type prefCollector struct {
	byTarget map[string]RelayedPref
	bits     map[string]*receiptBits
}

func newPrefCollector() *prefCollector {
	return &prefCollector{byTarget: map[string]RelayedPref{}, bits: map[string]*receiptBits{}}
}

func (c *prefCollector) putFor(family string) func(RelayedPref) {
	return func(p RelayedPref) {
		if strings.TrimSpace(p.TargetKey) == "" || strings.TrimSpace(p.Value) == "" {
			return
		}
		if _, exists := c.byTarget[p.TargetKey]; exists {
			return
		}
		if p.Plugin == "" {
			p.Plugin = family
		}
		c.byTarget[p.TargetKey] = p
	}
}

func (c *prefCollector) has(target string) bool {
	_, ok := c.byTarget[target]
	return ok
}

func (c *prefCollector) bit(family string) *receiptBits {
	b := c.bits[family]
	if b == nil {
		b = &receiptBits{}
		c.bits[family] = b
	}
	return b
}

func (c *prefCollector) drop(family, msg string) {
	b := c.bit(family)
	for _, m := range b.dropped {
		if m == msg {
			return
		}
	}
	b.dropped = append(b.dropped, msg)
}

func (c *prefCollector) note(family, msg string) {
	b := c.bit(family)
	for _, m := range b.notes {
		if m == msg {
			return
		}
	}
	b.notes = append(b.notes, msg)
}

func (c *prefCollector) prefs() []RelayedPref {
	out := make([]RelayedPref, 0, len(c.byTarget))
	for _, p := range c.byTarget {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TargetKey < out[j].TargetKey })
	return out
}

func pluginFamily(id, name string) string {
	lid := strings.ToLower(id)
	lname := strings.ToLower(name)
	switch {
	case strings.Contains(lid, "better-bibtex"):
		return familyBBT
	case strings.Contains(lid, "pdftranslate") || strings.Contains(lid, "pdf-translate") ||
		strings.HasPrefix(lid, "translate@") || strings.Contains(lname, "translate for zotero"):
		return familyTranslate
	case strings.Contains(lid, "zoterostyle") || strings.Contains(lid, "ethereal-style") || strings.Contains(lid, "zotero-style") ||
		strings.Contains(lname, "ethereal style"):
		return familyEthereal
	case strings.Contains(lid, "easyscholar") || strings.Contains(lid, "greener") || strings.Contains(lid, "greenfrog") ||
		strings.Contains(lid, "citation-count") || strings.Contains(lid, "citationcount"):
		return familyEasyScholar
	case strings.Contains(lid, "zotero-ocr") || strings.HasPrefix(lid, "ocr@"):
		return familyOCR
	case strings.Contains(lid, "zotero-mcp") || strings.HasPrefix(lid, "mcp@"):
		return familyMCP
	case strings.Contains(lid, "zotero-llm") || strings.Contains(lname, "llm for zotero"):
		return familyLLM
	case strings.HasPrefix(lid, "zoterogpt@") || strings.Contains(lname, "awesome gpt"):
		return familyGPT
	case strings.HasPrefix(lid, "knowledge4zotero@") || strings.Contains(lname, "better notes"):
		return familyNotes
	case strings.Contains(lid, "zoteroaddons@") || strings.Contains(lname, "add-on market"):
		return familyAddons
	case strings.Contains(lid, "zotfile") || strings.Contains(lid, "attanger") || strings.Contains(lid, "zotmoov"):
		return familyRename
	}
	return aiPluginFamily(lid, lname)
}

func buildReceipts(exts []ProfileExtension, prefs []RelayedPref, autoExports []BBTAutoExport, c *prefCollector) []PluginReceipt {
	out := make([]PluginReceipt, 0, len(exts))
	for _, ext := range exts {
		r := PluginReceipt{ID: ext.ID, Name: ext.Name, Family: pluginFamily(ext.ID, ext.Name)}
		switch {
		case ext.Builtin:
			r.Route, r.Reason = RouteBuiltin, ext.BuiltinReason
		case ext.Skip:
			r.Route, r.Reason = RouteSkip, ext.SkipReason
		default:
			r.Route = RouteXPI
			if ext.PrefCount > 0 {
				r.Carried = append(r.Carried, "插件自己的设置")
			}
		}
		if r.Family == familyBBT && len(autoExports) > 0 {
			r.Carried = append(r.Carried, fmt.Sprintf("自动导出 .bib 任务 %d 个", len(autoExports)))
		}
		out = append(out, attachFamily(r, prefs, c))
	}
	return out
}

func attachFamily(r PluginReceipt, prefs []RelayedPref, c *prefCollector) PluginReceipt {
	if r.Family == "" {
		return r
	}
	for _, p := range prefs {
		if p.Plugin == r.Family && p.Label != "" {
			r.Carried = append(r.Carried, p.Label)
		}
	}
	if c == nil {
		return r
	}
	if b := c.bits[r.Family]; b != nil {
		r.Dropped = append(r.Dropped, b.dropped...)
		r.Notes = append(r.Notes, b.notes...)
	}
	return r
}

func classifySkipPlugin(id, name string) (bool, string) {
	if pluginFamily(id, name) == familyAddons {
		return true, "它是给 Zotero 装插件用的，Gotero 里装插件不走它，默认不搬"
	}
	return false, ""
}

const mcpServerEnabledPref = "extensions.zotero.zotero-mcp-plugin.mcp.server.enabled"

const (
	mcpCarriedLabel = "允许本机 AI 工具读取文库（接替 Zotero MCP 插件）"
	mcpAddressNote  = "AI 工具里原来指向 Zotero MCP 插件的地址不能用了，到 Gotero 设置的 MCP 页复制新地址填进去；Gotero 的 MCP 只读，只接本机连接"
	mcpOffNote      = "Zotero MCP 插件当时是关着的，Gotero 的 MCP 也先不开，需要时到设置里打开"
)

func applyPluginPresence(exts []ProfileExtension, all map[string]any, c *prefCollector) {
	for _, ext := range exts {
		if pluginFamily(ext.ID, ext.Name) != familyMCP {
			continue
		}
		if on, ok := prefBoolVal(all, mcpServerEnabledPref); ok && !on {
			c.note(familyMCP, mcpOffNote)
			continue
		}
		c.putFor(familyMCP)(RelayedPref{SourceKey: mcpServerEnabledPref, TargetKey: "mcp.enabled", Value: "true", Label: mcpCarriedLabel})
		c.note(familyMCP, mcpAddressNote)
	}
}

var etherealLeftovers = []struct {
	prefix string
	msg    string
}{
	{"readTime.", "阅读时长列的进度条颜色和透明度：Gotero 的阅读时长列用统一样式"},
	{"annotationColumn.", "批注列的透明度：Gotero 的批注列用统一样式"},
	{"tagsColumn.", "标签列的间距：Gotero 的标签列用统一样式"},
	{"PDFStyles", "阅读器自定义 CSS：Gotero 的阅读器不是网页，CSS 用不上"},
}

func reportEtherealLeftovers(all map[string]any, c *prefCollector) {
	const prefix = "extensions.zotero.zoterostyle."
	for _, l := range etherealLeftovers {
		for k := range all {
			if strings.HasPrefix(k, prefix+l.prefix) {
				c.drop(familyEthereal, l.msg)
				break
			}
		}
	}
}

func withReadingReceipt(rs []PluginReceipt, readTime, progress int) []PluginReceipt {
	if readTime == 0 && progress == 0 {
		return rs
	}
	out := make([]PluginReceipt, len(rs))
	copy(out, rs)
	for i := range out {
		if out[i].Family != familyEthereal {
			continue
		}
		carried := append([]string(nil), out[i].Carried...)
		if readTime > 0 {
			carried = append(carried, fmt.Sprintf("%d 个条目的阅读时长", readTime))
		}
		if progress > 0 {
			carried = append(carried, fmt.Sprintf("%d 个条目的阅读进度", progress))
		}
		out[i].Carried = carried
	}
	return out
}

const betterNotesPrefix = "extensions.zotero.Knowledge4Zotero."

var betterNotesDefaultTemplates = map[string]bool{
	"[QuickInsertV2]": true, "[QuickInsertV3]": true, "[QuickImportV2]": true, "[QuickNoteV5]": true,
	"[ExportMDFileNameV2]": true, "[ExportMDFileHeaderV2]": true, "[ExportMDFileContent]": true, "[ExportLatexFileContent]": true,
}

// ExtractBetterNotesTemplates extracts non-default Better Notes custom templates from parsed prefs.js entries.
func ExtractBetterNotesTemplates(all map[string]any) []note.Template {
	keys := make([]string, 0)
	for k := range all {
		if name, ok := strings.CutPrefix(k, betterNotesPrefix+"template."); ok && !betterNotesDefaultTemplates[name] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	out := make([]note.Template, 0, len(keys))
	for _, k := range keys {
		name := strings.TrimPrefix(k, betterNotesPrefix+"template.")
		val, ok := prefStringVal(all, k)
		if !ok || strings.TrimSpace(val) == "" {
			continue
		}
		out = append(out, note.ParseBetterNotesTemplate(name, val))
	}
	return out
}

// ImportBetterNotesTemplatesFromPrefsJS reads custom Better Notes templates from a Zotero prefs.js file.
func ImportBetterNotesTemplatesFromPrefsJS(prefsPath string) ([]note.Template, error) {
	raw, err := os.ReadFile(prefsPath)
	if err != nil {
		return nil, err
	}
	return ExtractBetterNotesTemplates(ParsePrefsJS(string(raw))), nil
}

// DetectZoteroBetterNotesTemplates scans locally detected Zotero profiles for custom Better Notes templates.
func DetectZoteroBetterNotesTemplates() ([]note.Template, string, error) {
	profiles := DetectZoteroProfiles()
	if len(profiles) == 0 {
		return nil, "", fmt.Errorf("未检测到本地 Zotero 配置目录")
	}
	var all []note.Template
	var firstProfile string
	for _, prof := range profiles {
		p := filepath.Join(prof, "prefs.js")
		tpls, err := ImportBetterNotesTemplatesFromPrefsJS(p)
		if err != nil || len(tpls) == 0 {
			continue
		}
		if firstProfile == "" {
			firstProfile = p
		}
		all, _ = note.MergeImportedTemplates(all, tpls)
	}
	return all, firstProfile, nil
}

func reportBetterNotesLeftovers(all map[string]any, c *prefCollector) {
	tpls := ExtractBetterNotesTemplates(all)
	if len(tpls) > 0 {
		if encoded, err := note.MarshalTemplates(tpls, nil); err == nil {
			c.putFor(familyNotes)(RelayedPref{
				SourceKey: betterNotesPrefix + "template.*",
				TargetKey: note.PrefTemplates,
				Value:     encoded,
				Label:     fmt.Sprintf("自定义笔记模板 %d 个", len(tpls)),
			})
		}
	}
	if raw, ok := prefStringVal(all, betterNotesPrefix+"syncNoteIds"); ok {
		var ids []string
		if json.Unmarshal([]byte(raw), &ids) == nil {
			n := 0
			for _, id := range ids {
				if strings.TrimSpace(id) != "" {
					n++
				}
			}
			if n > 0 {
				c.drop(familyNotes, fmt.Sprintf("笔记同步到 Markdown 文件夹 %d 条：Gotero 不会自动同步，需要时用导出 Markdown", n))
			}
		}
	}
}
