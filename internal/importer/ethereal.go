package importer

import (
	"encoding/json"
	"html"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"gotero/internal/store"
)

// EtherealImportReport summarizes what was migrated from Ethereal Style & Zotero reading records.
type EtherealImportReport struct {
	ReadTimeItems int
	ProgressItems int
	HiddenNotes   int
}

type etherealReadingRecord struct {
	TotalPages int
	Pages      map[int]int // 1-based page -> total seconds
}

var htmlTagRE = regexp.MustCompile(`<[^>]+>`)

func stripHTMLKeepLines(raw string) string {
	s := htmlTagRE.ReplaceAllString(raw, "\n")
	s = html.UnescapeString(s)
	return strings.TrimSpace(s)
}

func parseEtherealReadingPayload(raw any) (etherealReadingRecord, bool) {
	m, ok := raw.(map[string]any)
	if !ok || len(m) == 0 {
		return etherealReadingRecord{}, false
	}
	pageTotal := toNonNegInt(m["page"])
	dataMap, ok := m["data"].(map[string]any)
	if !ok || len(dataMap) == 0 {
		return etherealReadingRecord{}, false
	}
	return buildEtherealRecord(pageTotal, dataMap)
}

func buildEtherealRecord(pageTotal int, dataMap map[string]any) (etherealReadingRecord, bool) {
	pages := make(map[int]int, len(dataMap))
	maxUnit := 0
	for k, v := range dataMap {
		idx, err := strconv.Atoi(strings.TrimSpace(k))
		if err != nil || idx < 0 {
			continue
		}
		secs := toNonNegInt(v)
		if secs <= 0 {
			continue
		}
		unit := idx + 1
		pages[unit] += secs
		if unit > maxUnit {
			maxUnit = unit
		}
	}
	if len(pages) == 0 {
		return etherealReadingRecord{}, false
	}
	total := pageTotal
	if maxUnit > total {
		total = maxUnit
	}
	return etherealReadingRecord{TotalPages: total, Pages: pages}, true
}

func toNonNegInt(v any) int {
	switch x := v.(type) {
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) || x <= 0 {
			return 0
		}
		return int(math.Round(x))
	case int:
		if x <= 0 {
			return 0
		}
		return x
	case int64:
		if x <= 0 {
			return 0
		}
		return int(x)
	case json.Number:
		if f, err := x.Float64(); err == nil && f > 0 {
			return int(math.Round(f))
		}
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(x), 64); err == nil && f > 0 {
			return int(math.Round(f))
		}
	}
	return 0
}

// parseEtherealNote parses both modern Addon Item notes (`<KEY>\n{"readingTime":{...}}`)
// and legacy ZoteroStyle notes (`{"itemKey":"...","pageNum":N,"pageTime":{...}}`).
func parseEtherealNote(rawHTML string) (string, etherealReadingRecord, bool) {
	txt := stripHTMLKeepLines(rawHTML)
	if txt == "" {
		return "", etherealReadingRecord{}, false
	}
	brace := strings.IndexByte(txt, '{')
	if brace < 0 {
		return "", etherealReadingRecord{}, false
	}
	header := strings.TrimSpace(txt[:brace])
	jsonPart := strings.TrimSpace(txt[brace:])

	var obj map[string]any
	if err := json.Unmarshal([]byte(jsonPart), &obj); err != nil {
		return "", etherealReadingRecord{}, false
	}

	// Modern format: first line is target item key, JSON has "readingTime".
	if rt, exists := obj["readingTime"]; exists {
		key := firstToken(header)
		if key == "" {
			return "", etherealReadingRecord{}, false
		}
		rec, ok := parseEtherealReadingPayload(rt)
		return key, rec, ok
	}

	// Legacy format: JSON has "itemKey", "pageNum", "pageTime".
	if pt, exists := obj["pageTime"]; exists {
		dataMap, ok := pt.(map[string]any)
		if !ok {
			return "", etherealReadingRecord{}, false
		}
		key, _ := obj["itemKey"].(string)
		key = strings.TrimSpace(key)
		if key == "" {
			key = firstToken(header)
		}
		if key == "" {
			return "", etherealReadingRecord{}, false
		}
		rec, ok := buildEtherealRecord(toNonNegInt(obj["pageNum"]), dataMap)
		return key, rec, ok
	}

	return "", etherealReadingRecord{}, false
}

func firstToken(s string) string {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return ""
	}
	return strings.TrimSpace(fields[0])
}

func mergeEtherealRecord(dst map[string]etherealReadingRecord, key string, rec etherealReadingRecord) {
	if key == "" || len(rec.Pages) == 0 {
		return
	}
	cur, exists := dst[key]
	if !exists {
		cp := make(map[int]int, len(rec.Pages))
		for u, s := range rec.Pages {
			cp[u] = s
		}
		dst[key] = etherealReadingRecord{TotalPages: rec.TotalPages, Pages: cp}
		return
	}
	if rec.TotalPages > cur.TotalPages {
		cur.TotalPages = rec.TotalPages
	}
	for u, s := range rec.Pages {
		cur.Pages[u] += s
		if u > cur.TotalPages {
			cur.TotalPages = u
		}
	}
	dst[key] = cur
}

func loadEtherealLocalStorageFile(path string) (map[string]etherealReadingRecord, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var root map[string]map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, err
	}
	out := map[string]etherealReadingRecord{}
	for key, entry := range root {
		if entry == nil {
			continue
		}
		if rec, ok := parseEtherealReadingPayload(entry["readingTime"]); ok {
			mergeEtherealRecord(out, strings.TrimSpace(key), rec)
		}
	}
	return out, nil
}

func readProfilePrefsForEthereal(profileDir string) (addonKey, storageIn, storageFile string) {
	if strings.TrimSpace(profileDir) == "" {
		return "", "", ""
	}
	raw, err := os.ReadFile(filepath.Join(profileDir, "prefs.js"))
	if err != nil {
		return "", "", ""
	}
	all := ParsePrefsJS(string(raw))
	addonKey, _ = prefStringVal(all, "extensions.zotero.Zotero.AddonItem.key")
	storageIn, _ = prefStringVal(all, "extensions.zotero.zoterostyle.storage.in")
	storageFile, _ = prefStringVal(all, "extensions.zotero.zoterostyle.storage.filename")
	return addonKey, storageIn, storageFile
}

// CountPendingEtherealNotes counts how many Ethereal Style readingTime notes currently sit in the store
// under Addon Item / ZoteroStyle entries and could be imported into read_time.
func CountPendingEtherealNotes(db *store.Store) int {
	if db == nil {
		return 0
	}
	parents := findEtherealAddonParents(db, "")
	if len(parents) == 0 {
		return 0
	}
	n := 0
	for _, pid := range parents {
		r, err := db.Query(`SELECT n.html FROM notes n JOIN items i ON i.id=n.item WHERE n.parent=? AND i.deleted=0`, pid)
		if err != nil {
			continue
		}
		for r.Next() {
			if _, _, ok := parseEtherealNote(r.Str("html")); ok {
				n++
			}
		}
	}
	return n
}

func findEtherealAddonParents(db *store.Store, addonKey string) []int64 {
	seen := map[int64]bool{}
	var out []int64
	add := func(id int64) {
		if id > 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	if addonKey != "" {
		if r, err := db.Query(`SELECT id FROM items WHERE key=? AND deleted=0`, addonKey); err == nil {
			for r.Next() {
				add(r.Int("id"))
			}
		}
	}
	if r, err := db.Query(`SELECT id FROM items WHERE deleted=0 AND title IN ('Addon Item', 'ZoteroStyle') AND type IN ('computerProgram', 'document', 'webpage', 'note')`); err == nil {
		for r.Next() {
			add(r.Int("id"))
		}
	}
	return out
}

// ImportEtherealReadingData extracts Ethereal Style per-page reading times (from Addon Item /
// ZoteroStyle child notes and optional local JSON storage) into Gotero's read_time table, hides
// those plugin-internal JSON notes from library list & full-text search without deleting them,
// and backfills view_state + read_progress from Zotero's syncedSettings lastPageIndex_u_* records.
// Safe to run idempotently on both freshly migrated and already-migrated Gotero databases.
func ImportEtherealReadingData(db *store.Store, zoteroDir, profileDir string) (EtherealImportReport, error) {
	var rep EtherealImportReport
	if db == nil {
		return rep, nil
	}
	addonKey, storageIn, storageFile := readProfilePrefsForEthereal(profileDir)

	records := map[string]etherealReadingRecord{}
	var hideParentIDs []int64
	var hideNoteIDs []int64

	// 1. Scan Addon Item / ZoteroStyle notes inside gotero.db.
	for _, pid := range findEtherealAddonParents(db, addonKey) {
		r, err := db.Query(`SELECT n.item AS id, n.html AS html FROM notes n JOIN items i ON i.id=n.item WHERE n.parent=? AND i.deleted=0 ORDER BY n.item`, pid)
		if err != nil {
			continue
		}
		validForParent := 0
		for r.Next() {
			nid := r.Int("id")
			key, rec, ok := parseEtherealNote(r.Str("html"))
			if !ok {
				continue
			}
			mergeEtherealRecord(records, key, rec)
			hideNoteIDs = append(hideNoteIDs, nid)
			validForParent++
		}
		if validForParent > 0 {
			hideParentIDs = append(hideParentIDs, pid)
		}
	}

	// 2. Also load local JSON storage if Ethereal Style was configured with storage.in = "file".
	if strings.EqualFold(storageIn, "file") && storageFile != "" {
		candidates := []string{storageFile}
		if zoteroDir != "" && !filepath.IsAbs(storageFile) {
			candidates = append(candidates,
				filepath.Join(zoteroDir, storageFile),
				filepath.Join(zoteroDir, storageFile+".json"),
			)
		}
		for _, p := range candidates {
			if recs, err := loadEtherealLocalStorageFile(p); err == nil && len(recs) > 0 {
				for k, rec := range recs {
					mergeEtherealRecord(records, k, rec)
				}
				break
			}
		}
	}

	// Map parent key -> parent item ID & primary PDF attachment ID (if any).
	parentByKey := map[string]int64{}
	if r, err := db.Query(`SELECT id, key FROM items WHERE deleted=0 AND parent=0`); err == nil {
		for r.Next() {
			if k := r.Str("key"); k != "" {
				parentByKey[k] = r.Int("id")
			}
		}
	}
	pdfByParent := map[int64]int64{}
	attParent := map[int64]int64{}
	attByKey := map[string]int64{}
	if r, err := db.Query(`SELECT a.item AS id, a.parent AS parent, a.content_type AS ct, i.key AS key
		FROM attachments a JOIN items i ON i.id=a.item WHERE i.deleted=0 ORDER BY a.item`); err == nil {
		for r.Next() {
			aid := r.Int("id")
			pid := r.Int("parent")
			ct := r.Str("ct")
			if k := r.Str("key"); k != "" {
				attByKey[k] = aid
			}
			attParent[aid] = pid
			if ct == "application/pdf" && pid != 0 {
				if _, exists := pdfByParent[pid]; !exists {
					pdfByParent[pid] = aid
				}
			}
		}
	}

	// Check which items already have read_time so repeated imports remain idempotent.
	existingRT := map[int64]bool{}
	if r, err := db.Query(`SELECT DISTINCT item FROM read_time`); err == nil {
		for r.Next() {
			existingRT[r.Int("item")] = true
		}
	}

	// 3. Write merged Ethereal Style per-page seconds into read_time.
	now := time.Now()
	day := now.Format(store.ReadTimeDayFormat)
	nowUnix := now.Unix()
	totalPagesByTarget := map[int64]int{}
	maxReadByTarget := map[int64]int{}

	keys := make([]string, 0, len(records))
	for k := range records {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var rtStmts []store.Stmt
	for _, key := range keys {
		rec := records[key]
		targetID := int64(0)
		if pid, ok := parentByKey[key]; ok {
			if aid, hasPDF := pdfByParent[pid]; hasPDF {
				targetID = aid
			} else {
				targetID = pid
			}
		} else if aid, ok := attByKey[key]; ok {
			targetID = aid
		}
		if targetID == 0 {
			continue
		}
		if rec.TotalPages > totalPagesByTarget[targetID] {
			totalPagesByTarget[targetID] = rec.TotalPages
		}
		for u := range rec.Pages {
			if u > maxReadByTarget[targetID] {
				maxReadByTarget[targetID] = u
			}
		}
		if existingRT[targetID] {
			continue
		}
		units := make([]int, 0, len(rec.Pages))
		for u := range rec.Pages {
			units = append(units, u)
		}
		sort.Ints(units)
		for _, u := range units {
			secs := rec.Pages[u]
			if secs <= 0 {
				continue
			}
			rtStmts = append(rtStmts, store.Stmt{
				SQL: `INSERT INTO read_time(item, kind, unit, total, day, secs, updated) VALUES(?,?,?,?,?,?,?)
					ON CONFLICT(item, kind, unit, day) DO UPDATE SET
						secs=read_time.secs+excluded.secs,
						total=CASE WHEN excluded.total>read_time.total THEN excluded.total ELSE read_time.total END,
						updated=excluded.updated`,
				Args: []any{targetID, store.ReadTimeKindPDF, u, rec.TotalPages, day, secs, nowUnix},
			})
		}
		existingRT[targetID] = true
		rep.ReadTimeItems++
	}
	if len(rtStmts) > 0 {
		if err := writeChunks(db, rtStmts, 2000); err != nil {
			return rep, err
		}
	}

	// 4. Hide plugin-internal Addon Item & JSON notes from library list & search index (keep rows for sync safety).
	if len(hideParentIDs) > 0 || len(hideNoteIDs) > 0 {
		var hideStmts []store.Stmt
		hideAll := append(append([]int64(nil), hideParentIDs...), hideNoteIDs...)
		for _, id := range hideAll {
			hideStmts = append(hideStmts,
				store.Stmt{SQL: `UPDATE items SET listable=0 WHERE id=?`, Args: []any{id}},
				store.Stmt{SQL: `DELETE FROM bodies WHERE item=?`, Args: []any{id}},
				store.Stmt{SQL: `DELETE FROM search WHERE rowid=?`, Args: []any{id}},
			)
		}
		if err := writeChunks(db, hideStmts, 2000); err != nil {
			return rep, err
		}
		rep.HiddenNotes = len(hideNoteIDs)
	}

	// 5. Backfill view_state & read_progress from Zotero's syncedSettings lastPageIndex_u_<attKey>
	//    and fallback to Ethereal Style maxReadPage / TotalPages when no progress exists yet.
	fulltextPages := map[int64]int{}
	if r, err := db.Query(`SELECT item, total_pages FROM fulltext_doc WHERE total_pages > 0`); err == nil {
		for r.Next() {
			fulltextPages[r.Int("item")] = int(r.Int("total_pages"))
		}
	}
	existingProg := map[int64]bool{}
	if r, err := db.Query(`SELECT item FROM read_progress`); err == nil {
		for r.Next() {
			existingProg[r.Int("item")] = true
		}
	}
	existingView := map[int64]bool{}
	if r, err := db.Query(`SELECT item FROM view_state`); err == nil {
		for r.Next() {
			existingView[r.Int("item")] = true
		}
	}

	var progStmts []store.Stmt
	if r, err := db.Query(`SELECT key, json FROM sync_setting WHERE key LIKE 'lastPageIndex_u_%'`); err == nil {
		for r.Next() {
			attKey := strings.TrimPrefix(r.Str("key"), "lastPageIndex_u_")
			aid, ok := attByKey[attKey]
			if !ok || aid == 0 {
				continue
			}
			pageIdx, ok := parseSyncLastPageIndex(r.Str("json"))
			if !ok || pageIdx < 0 {
				continue
			}
			if !existingView[aid] {
				stateJSON := `{"pageIndex":` + strconv.Itoa(pageIdx) + `}`
				progStmts = append(progStmts, store.Stmt{
					SQL:  `INSERT OR IGNORE INTO view_state(item, state) VALUES(?,?)`,
					Args: []any{aid, stateJSON},
				})
				existingView[aid] = true
			}
			if existingProg[aid] {
				continue
			}
			total := fulltextPages[aid]
			if t := totalPagesByTarget[aid]; t > total {
				total = t
			}
			if pid := attParent[aid]; pid != 0 {
				if t := totalPagesByTarget[pid]; t > total {
					total = t
				}
			}
			pos := pageIdx + 1
			if total >= pos && total > 0 {
				pct := calcProgressPct(pos, total)
				if pct > 0 {
					progStmts = append(progStmts, store.Stmt{
						SQL:  `INSERT OR IGNORE INTO read_progress(item, kind, pct, pos, total, updated) VALUES(?,?,?,?,?,?)`,
						Args: []any{aid, store.ReadKindPDF, pct, pos, total, nowUnix},
					})
					existingProg[aid] = true
					rep.ProgressItems++
				}
			}
		}
	}

	// Fallback progress from Ethereal Style maxReadPage/TotalPages for items without lastPageIndex.
	for targetID, maxP := range maxReadByTarget {
		if existingProg[targetID] || maxP <= 0 {
			continue
		}
		total := totalPagesByTarget[targetID]
		if total < maxP {
			total = maxP
		}
		pct := calcProgressPct(maxP, total)
		if pct <= 0 {
			continue
		}
		progStmts = append(progStmts, store.Stmt{
			SQL:  `INSERT OR IGNORE INTO read_progress(item, kind, pct, pos, total, updated) VALUES(?,?,?,?,?,?)`,
			Args: []any{targetID, store.ReadKindPDF, pct, maxP, total, nowUnix},
		})
		existingProg[targetID] = true
		rep.ProgressItems++
	}

	if len(progStmts) > 0 {
		if err := writeChunks(db, progStmts, 2000); err != nil {
			return rep, err
		}
	}
	return rep, nil
}

func parseSyncLastPageIndex(raw string) (int, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, false
	}
	var wrapped struct {
		Value any `json:"value"`
	}
	if err := json.Unmarshal([]byte(raw), &wrapped); err == nil && wrapped.Value != nil {
		return parseStrictInt(wrapped.Value)
	}
	var direct any
	if err := json.Unmarshal([]byte(raw), &direct); err == nil && direct != nil {
		return parseStrictInt(direct)
	}
	return 0, false
}

func parseStrictInt(v any) (int, bool) {
	switch x := v.(type) {
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) || math.Trunc(x) != x || x < 0 {
			return 0, false
		}
		return int(x), true
	case int:
		return x, x >= 0
	case int64:
		return int(x), x >= 0
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(x))
		return n, err == nil && n >= 0
	}
	return 0, false
}

func calcProgressPct(pos, total int) int {
	if pos <= 0 || total <= 0 {
		return 0
	}
	pct := (pos*200 + total) / (2 * total)
	if pct > 100 {
		return 100
	}
	if pct < 1 {
		return 1
	}
	return pct
}
