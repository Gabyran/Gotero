package importer

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
)

type pluginRootFile struct {
	Name  string
	Label string
}

type pluginDataSpec struct {
	ID          string
	TablePrefix string
	TableLabel  string
	RootFiles   []pluginRootFile
}

var pluginDataSpecs = []pluginDataSpec{
	{
		ID:          "zotero-llm@github.com.yilewang",
		TablePrefix: "llm_for_zotero_",
		TableLabel:  "AI 对话记录 %d 段（连同智能体记忆和研究计划）",
		RootFiles: []pluginRootFile{
			{Name: "llm-for-zotero", Label: "自定义技能"},
			{Name: "llm-for-zotero-index.sqlite", Label: "文库全文检索索引"},
		},
	},
	{
		ID: "zoterogpt@polygon.org",
		RootFiles: []pluginRootFile{
			{Name: "zoterogpt", Label: "聊天记录"},
		},
	},
}

type pluginDataResult struct {
	ID      string
	Carried []string
	Dropped []string
}

func pluginDataSpecFor(id string) (pluginDataSpec, bool) {
	for _, s := range pluginDataSpecs {
		if strings.EqualFold(s.ID, id) {
			return s, true
		}
	}
	return pluginDataSpec{}, false
}

func relayPluginData(zoteroDir, keepFrom, tmp string, summary ProfileSummary, opts RelayOptions) []pluginDataResult {
	if opts.SkipRelayXPIs || strings.TrimSpace(zoteroDir) == "" {
		return nil
	}
	var allow map[string]bool
	if opts.ExtensionIDs != nil {
		allow = map[string]bool{}
		for _, id := range opts.ExtensionIDs {
			allow[id] = true
		}
	}
	var out []pluginDataResult
	for _, ext := range summary.Extensions {
		if ext.Builtin || ext.ID == "" || (allow != nil && !allow[ext.ID]) {
			continue
		}
		spec, ok := pluginDataSpecFor(ext.ID)
		if !ok {
			continue
		}
		r := pluginDataResult{ID: ext.ID}
		pluginDir := filepath.Join(tmp, "extensions", "data", url.PathEscape(ext.ID))
		if spec.TablePrefix != "" {
			copied, n, err := copyPluginTables(zoteroDir, filepath.Join(pluginDir, "zotero.sqlite"), spec.TablePrefix)
			switch {
			case err != nil:
				r.Dropped = append(r.Dropped, "AI 对话记录：没搬成，原数据还在 Zotero 里，没动")
			case copied:
				r.Carried = append(r.Carried, fmt.Sprintf(spec.TableLabel, n))
			}
		}
		for _, f := range spec.RootFiles {
			copied, err := copyPluginRootFile(zoteroDir, keepFrom, tmp, f.Name)
			switch {
			case err != nil:
				r.Dropped = append(r.Dropped, f.Label+"：没搬成，原文件还在 Zotero 数据目录里，没动")
			case copied:
				r.Carried = append(r.Carried, f.Label)
			}
		}
		if len(r.Carried) > 0 || len(r.Dropped) > 0 {
			out = append(out, r)
		}
	}
	return out
}

func copyWithSidecars(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := copyFile(src, dst); err != nil {
		return err
	}
	if !strings.HasSuffix(src, ".sqlite") {
		return nil
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(src + suffix); err != nil {
			continue
		}
		if err := copyFile(src+suffix, dst+suffix); err != nil {
			return err
		}
	}
	return nil
}

func copyPluginRootFile(zoteroDir, keepFrom, tmp, name string) (bool, error) {
	dst := filepath.Join(tmp, name)
	if _, err := os.Stat(dst); err == nil {
		return false, nil
	}
	if keepFrom != "" {
		if info, err := os.Stat(filepath.Join(keepFrom, name)); err == nil {
			if info.IsDir() {
				return false, copyTree(filepath.Join(keepFrom, name), dst)
			}
			return false, copyWithSidecars(filepath.Join(keepFrom, name), dst)
		}
	}
	src := filepath.Join(zoteroDir, name)
	info, err := os.Stat(src)
	if err != nil {
		return false, nil
	}
	if info.IsDir() {
		return true, copyTree(src, dst)
	}
	return true, copyWithSidecars(src, dst)
}

func quoteIdent(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

func copyPluginTables(zoteroDir, dstPath, prefix string) (bool, int, error) {
	ctx := context.Background()
	srcTmp, err := os.MkdirTemp("", "gotero-plugindata-")
	if err != nil {
		return false, 0, err
	}
	defer os.RemoveAll(srcTmp)
	srcCopy := filepath.Join(srcTmp, "zotero.sqlite")
	if err := copyWithSidecars(filepath.Join(zoteroDir, "zotero.sqlite"), srcCopy); err != nil {
		return false, 0, err
	}

	src, err := sqlite.Open(ctx, srcCopy, sqlite.OpenOptions{ReadOnly: true, BusyTimeout: 5 * time.Second})
	if err != nil {
		return false, 0, err
	}
	defer src.Close()
	type obj struct{ typ, name, sql string }
	rows, err := src.Query(ctx, `SELECT type, name, sql FROM sqlite_master WHERE sql IS NOT NULL AND substr(tbl_name, 1, ?) = ? AND type IN ('table','index','trigger','view') ORDER BY CASE type WHEN 'table' THEN 0 WHEN 'index' THEN 1 WHEN 'view' THEN 2 ELSE 3 END, rowid`, len(prefix), prefix)
	if err != nil {
		return false, 0, err
	}
	var tables, rest []obj
	for _, v := range rows.Values {
		t, _ := v[0].(string)
		n, _ := v[1].(string)
		q, _ := v[2].(string)
		o := obj{t, n, q}
		if t == "table" {
			tables = append(tables, o)
		} else {
			rest = append(rest, o)
		}
	}
	if len(tables) == 0 {
		return false, 0, nil
	}

	_, statErr := os.Stat(dstPath)
	created := os.IsNotExist(statErr)
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return false, 0, err
	}
	dst, err := sqlite.Open(ctx, dstPath, sqlite.OpenOptions{BusyTimeout: 5 * time.Second})
	if err != nil {
		return false, 0, err
	}
	var made []string
	fail := func(err error) (bool, int, error) {
		if !created {
			var drops []sqlite.Statement
			for _, o := range rest {
				kind := strings.ToUpper(o.typ)
				drops = append(drops, sqlite.Statement{SQL: "DROP " + kind + " IF EXISTS " + quoteIdent(o.name)})
			}
			for _, n := range made {
				drops = append(drops, sqlite.Statement{SQL: "DROP TABLE IF EXISTS " + quoteIdent(n)})
			}
			_, _ = dst.Transaction(ctx, drops)
		}
		dst.Close()
		if created {
			for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
				os.Remove(dstPath + suffix)
			}
		}
		return false, 0, err
	}
	existing, err := dst.Query(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND substr(name, 1, ?) = ?`, len(prefix), prefix)
	if err != nil {
		return fail(err)
	}
	if len(existing.Values) > 0 {
		if n, _ := existing.Values[0][0].(int64); n > 0 {
			dst.Close()
			return false, 0, nil
		}
	}

	const page = 500
	convs := 0
	for _, o := range tables {
		if _, err := dst.Transaction(ctx, []sqlite.Statement{{SQL: o.sql}}); err != nil {
			return fail(err)
		}
		made = append(made, o.name)
		total := 0
		for off := 0; ; off += page {
			r, err := src.Query(ctx, "SELECT * FROM "+quoteIdent(o.name)+" LIMIT ? OFFSET ?", page, off)
			if err != nil {
				return fail(err)
			}
			if len(r.Values) == 0 {
				break
			}
			cols := make([]string, len(r.Columns))
			marks := make([]string, len(r.Columns))
			for i, c := range r.Columns {
				cols[i], marks[i] = quoteIdent(c), "?"
			}
			ins := "INSERT INTO " + quoteIdent(o.name) + "(" + strings.Join(cols, ",") + ") VALUES(" + strings.Join(marks, ",") + ")"
			stmts := make([]sqlite.Statement, len(r.Values))
			for i, v := range r.Values {
				stmts[i] = sqlite.Statement{SQL: ins, Args: v}
			}
			if _, err := dst.Transaction(ctx, stmts); err != nil {
				return fail(err)
			}
			total += len(r.Values)
			if len(r.Values) < page {
				break
			}
		}
		if strings.HasSuffix(o.name, "_conversations") {
			convs += total
		}
	}
	if len(rest) > 0 {
		stmts := make([]sqlite.Statement, len(rest))
		for i, o := range rest {
			stmts[i] = sqlite.Statement{SQL: o.sql}
		}
		if _, err := dst.Transaction(ctx, stmts); err != nil {
			return fail(err)
		}
	}
	if err := dst.Close(); err != nil {
		return false, 0, err
	}
	return true, convs, nil
}

func withPluginDataReceipts(rs []PluginReceipt, data []pluginDataResult) []PluginReceipt {
	if len(data) == 0 {
		return rs
	}
	out := make([]PluginReceipt, len(rs))
	copy(out, rs)
	for _, d := range data {
		for i := range out {
			if !strings.EqualFold(out[i].ID, d.ID) {
				continue
			}
			out[i].Carried = append(append([]string(nil), out[i].Carried...), d.Carried...)
			out[i].Dropped = append(append([]string(nil), out[i].Dropped...), d.Dropped...)
		}
	}
	return out
}
