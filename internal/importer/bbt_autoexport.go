package importer

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"gotero/internal/autobib"
	"gotero/model"
)

const bbtAutoExportPrefix = "extensions.zotero.translators.better-bibtex.autoExport."

const (
	bbtTranslatorBibTeX   = "ca65189f-8815-4afe-8c8b-8c7c15f0edca"
	bbtTranslatorBibLaTeX = "f895aa0d-f28e-47fe-b247-2ea77c6ed583"
)

type BBTAutoExport struct {
	SourceKey    string
	Path         string
	Type         string
	ID           int64
	TranslatorID string
	Enabled      bool
}

func (e BBTAutoExport) format() string {
	switch strings.ToLower(e.TranslatorID) {
	case bbtTranslatorBibTeX:
		return autobib.FormatBibTeX
	case bbtTranslatorBibLaTeX:
		return autobib.FormatBibLaTeX
	}
	return ""
}

func parseBBTAutoExports(all map[string]any, c *prefCollector) []BBTAutoExport {
	var out []BBTAutoExport
	keys := make([]string, 0)
	for k := range all {
		if strings.HasPrefix(k, bbtAutoExportPrefix) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		raw, ok := prefStringVal(all, k)
		if !ok {
			continue
		}
		var job struct {
			Path         string `json:"path"`
			Type         string `json:"type"`
			ID           any    `json:"id"`
			TranslatorID string `json:"translatorID"`
			Enabled      *bool  `json:"enabled"`
		}
		if json.Unmarshal([]byte(raw), &job) != nil || strings.TrimSpace(job.Path) == "" {
			continue
		}
		e := BBTAutoExport{SourceKey: k, Path: strings.TrimSpace(job.Path), Type: job.Type, TranslatorID: job.TranslatorID, Enabled: job.Enabled == nil || *job.Enabled}
		switch v := job.ID.(type) {
		case float64:
			e.ID = int64(v)
		case string:
			fmt.Sscan(v, &e.ID)
		}
		switch {
		case e.format() == "":
			c.drop(familyBBT, "自动导出 "+e.Path+"：Gotero 只会自动导出 BibTeX 和 BibLaTeX")
			continue
		case e.Type != "collection" && e.Type != "library":
			c.drop(familyBBT, "自动导出 "+e.Path+"：Gotero 不认识这种导出范围")
			continue
		case !e.Enabled:
			c.drop(familyBBT, "自动导出 "+e.Path+"：原来就是停用的")
			continue
		}
		out = append(out, e)
	}
	return out
}

func newTargetID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

func bbtAutoExportTargets(jobs []BBTAutoExport, cols []model.Collection, libs []model.Library) ([]autobib.Target, []string) {
	byID := make(map[int64]model.Collection, len(cols))
	for _, col := range cols {
		byID[col.ID] = col
	}
	userLib := 1
	libOK := map[int]bool{}
	for _, l := range libs {
		libOK[int(l.ID)] = true
		if l.Type == "user" {
			userLib = int(l.ID)
		}
	}
	var out []autobib.Target
	var missed []string
	seen := map[string]bool{}
	for _, e := range jobs {
		if seen[e.Path] {
			continue
		}
		t := autobib.Target{ID: newTargetID(), Path: e.Path, Format: e.format()}
		switch e.Type {
		case "collection":
			col, ok := byID[e.ID]
			if !ok || col.Key == "" {
				missed = append(missed, e.Path)
				continue
			}
			t.LibraryID, t.CollectionKey, t.ScopeName = col.Library, col.Key, col.Name
		case "library":
			lib := int(e.ID)
			if !libOK[lib] {
				missed = append(missed, e.Path)
				continue
			}
			t.LibraryID, t.ScopeName = lib, "我的文库"
			if lib != userLib {
				t.ScopeName = fmt.Sprintf("文库 %d", lib)
			}
		}
		seen[e.Path] = true
		out = append(out, t)
	}
	return out, missed
}

func bbtAutoExportPref(jobs []BBTAutoExport, cols []model.Collection, libs []model.Library) (RelayedPref, []string, bool) {
	targets, missed := bbtAutoExportTargets(jobs, cols, libs)
	if len(targets) == 0 {
		return RelayedPref{}, missed, false
	}
	b, err := json.Marshal(targets)
	if err != nil {
		return RelayedPref{}, missed, false
	}
	return RelayedPref{
		SourceKey: bbtAutoExportPrefix + "*",
		TargetKey: autobib.PrefKey,
		Value:     string(b),
		Label:     "Better BibTeX 自动导出 .bib 任务",
		Plugin:    familyBBT,
	}, missed, true
}

func addBBTAutoExportPref(ps *ProfileSummary, cols []model.Collection, libs []model.Library) []PluginReceipt {
	if len(ps.BBTAutoExports) == 0 {
		return ps.Receipts
	}
	pref, missed, ok := bbtAutoExportPref(ps.BBTAutoExports, cols, libs)
	if ok {
		ps.MappedPrefs = append(ps.MappedPrefs, pref)
	}
	if len(missed) == 0 {
		return ps.Receipts
	}
	out := make([]PluginReceipt, len(ps.Receipts))
	copy(out, ps.Receipts)
	for i := range out {
		if out[i].Family != familyBBT {
			continue
		}
		dropped := append([]string(nil), out[i].Dropped...)
		for _, p := range missed {
			dropped = append(dropped, "自动导出 "+p+"：对应的分类在文库里找不到了")
		}
		out[i].Dropped = dropped
	}
	return out
}
