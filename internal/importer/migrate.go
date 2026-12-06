package importer

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"gotero/internal/platform"
	"gotero/internal/store"
)

var (
	ErrLibraryExists = errors.New("importer: 目标目录里已经有 gotero 库")
	ErrZoteroTooOld  = errors.New("这个 Zotero 数据库版本太旧，请先用 Zotero 7 打开一次完成升级，再来迁移")
	userHomeDir      = os.UserHomeDir
)

type zoteroTable struct {
	name string
	cols []string
}

var zoteroTables = []zoteroTable{
	{"version", []string{"schema", "version"}},
	{"libraries", []string{"libraryID", "type", "version"}},
	{"items", []string{"itemID", "itemTypeID", "libraryID", "key", "version", "synced", "dateAdded", "dateModified"}},
	{"itemTypesCombined", []string{"itemTypeID", "typeName"}},
	{"deletedItems", []string{"itemID", "dateDeleted"}},
	{"itemData", []string{"itemID", "fieldID", "valueID"}},
	{"fieldsCombined", []string{"fieldID", "fieldName"}},
	{"itemDataValues", []string{"valueID", "value"}},
	{"itemCreators", []string{"itemID", "creatorID", "creatorTypeID", "orderIndex"}},
	{"creators", []string{"creatorID", "lastName", "firstName", "fieldMode"}},
	{"creatorTypes", []string{"creatorTypeID", "creatorType"}},
	{"itemTags", []string{"itemID", "tagID", "type"}},
	{"tags", []string{"tagID", "name"}},
	{"itemNotes", []string{"itemID", "parentItemID", "title", "note"}},
	{"itemAnnotations", []string{"itemID", "parentItemID", "type", "authorName", "text", "comment", "color", "pageLabel", "sortIndex", "position", "isExternal"}},
	{"itemAttachments", []string{"itemID", "parentItemID", "linkMode", "contentType", "path", "syncState", "storageHash", "storageModTime"}},
	{"collections", []string{"collectionID", "collectionName", "parentCollectionID", "libraryID", "key", "version", "synced"}},
	{"collectionItems", []string{"collectionID", "itemID"}},
	{"itemRelations", []string{"itemID", "predicateID", "object"}},
	{"relationPredicates", []string{"predicateID", "predicate"}},
	{"savedSearches", []string{"savedSearchID", "savedSearchName", "libraryID", "key", "version", "synced"}},
	{"savedSearchConditions", []string{"savedSearchID", "condition", "operator", "value", "searchConditionID"}},
	{"syncedSettings", []string{"setting", "libraryID", "value", "version", "synced"}},
}

type Summary struct {
	Items       int
	Attachments int
	Notes       int
	Annotations int
	Collections int
	StorageSize int64
	Modified    time.Time
	Schema      int
}

type MigrateOptions struct {
	ZoteroDir          string
	DataDir            string
	Replace            bool
	PreserveLocalState *bool
	ProfileDir         string
	RelayProfile       bool
	RelayExtensionIDs  []string
	SkipRelayPrefs     bool
	SkipRelayXPIs      bool
	ExternalAI         []ExternalAISource
	Progress           func(Progress)
	BeforeSwap         func() error
}

type Progress struct {
	Stage string
	Done  int
	Total int
}

type ZoteroEnv struct {
	Home         string
	AppData      string
	LocalAppData string
}

func DetectZoteroDirs() []string {
	home, err := userHomeDir()
	if err != nil {
		home = ""
	}
	env := ZoteroEnv{Home: home, AppData: os.Getenv("APPDATA"), LocalAppData: os.Getenv("LOCALAPPDATA")}
	out := DetectZoteroDirsFor(runtime.GOOS, env)
	if len(out) == 0 && platform.Normalize(runtime.GOOS) == platform.Darwin {
		for _, path := range spotlightFind() {
			if throwawayPath(path) {
				continue
			}
			if dir, ok := zoteroDirAt(filepath.Dir(path)); ok && !slices.Contains(out, dir) {
				out = append(out, dir)
			}
		}
	}
	return out
}

func zoteroProfileRoots(goos string, env ZoteroEnv) []string {
	var roots []string
	switch platform.Normalize(goos) {
	case platform.Darwin:
		if env.Home != "" {
			roots = append(roots,
				filepath.Join(env.Home, "Library", "Application Support", "Zotero", "Profiles"),
				filepath.Join(env.Home, ".zotero", "zotero"),
			)
		}
		if env.AppData != "" {
			roots = append(roots, filepath.Join(env.AppData, "Zotero", "Zotero", "Profiles"))
		}
	case platform.Windows:
		if env.AppData != "" {
			roots = append(roots,
				filepath.Join(env.AppData, "Zotero", "Zotero", "Profiles"),
				filepath.Join(env.AppData, "Zotero", "Profiles"),
			)
		}
		if env.Home != "" {
			roots = append(roots, filepath.Join(env.Home, "AppData", "Roaming", "Zotero", "Zotero", "Profiles"))
		}
	default:
		if env.Home != "" {
			roots = append(roots, filepath.Join(env.Home, ".zotero", "zotero"))
		}
		if env.AppData != "" {
			roots = append(roots, filepath.Join(env.AppData, "Zotero", "Zotero", "Profiles"))
		}
	}
	return roots
}

func zoteroDirAt(dir string) (string, bool) {
	if strings.TrimSpace(dir) == "" {
		return "", false
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", false
	}
	abs = filepath.Clean(abs)
	if _, err := os.Stat(filepath.Join(abs, "zotero.sqlite")); err != nil {
		return "", false
	}
	return abs, true
}

func DetectZoteroDirsFor(goos string, env ZoteroEnv) []string {
	var out []string
	seen := map[string]bool{}
	add := func(dir string) {
		abs, ok := zoteroDirAt(dir)
		if !ok || seen[abs] {
			return
		}
		seen[abs] = true
		out = append(out, abs)
	}

	for _, root := range zoteroProfileRoots(goos, env) {
		entries, err := os.ReadDir(root)
		if err == nil {
			for _, e := range entries {
				if !e.IsDir() {
					continue
				}
				if dir, ok := dataDirPref(filepath.Join(root, e.Name(), "prefs.js")); ok {
					add(dir)
				}
			}
		}
		for _, profile := range profileDirsFromINI(root) {
			if dir, ok := dataDirPref(filepath.Join(profile, "prefs.js")); ok {
				add(dir)
			}
		}
		if strings.EqualFold(filepath.Base(root), "Profiles") {
			for _, profile := range profileDirsFromINI(filepath.Dir(root)) {
				if dir, ok := dataDirPref(filepath.Join(profile, "prefs.js")); ok {
					add(dir)
				}
			}
		}
	}
	if env.Home != "" {
		add(filepath.Join(env.Home, "Zotero"))
	}
	if platform.Normalize(goos) == platform.Windows && env.LocalAppData != "" {
		add(filepath.Join(env.LocalAppData, "Zotero"))
	}
	return out
}

func profileDirsFromINI(root string) []string {
	raw, err := os.ReadFile(filepath.Join(root, "profiles.ini"))
	if err != nil {
		return nil
	}
	var out []string
	rel := true
	var path string
	flush := func() {
		if path == "" {
			return
		}
		dir := path
		if rel {
			dir = filepath.Join(root, path)
		}
		out = append(out, dir)
		path = ""
		rel = true
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			flush()
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "path":
			path = filepath.Clean(strings.TrimSpace(value))
		case "isrelative":
			rel = strings.TrimSpace(value) != "0"
		}
	}
	flush()
	return out
}

const spotlightTimeout = 2 * time.Second

var spotlightFind = func() []string {
	if runtime.GOOS != "darwin" {
		return nil
	}
	bin, err := exec.LookPath("mdfind")
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), spotlightTimeout)
	defer cancel()
	raw, err := exec.CommandContext(ctx, bin, `kMDItemFSName == "zotero.sqlite"`).Output()
	if err != nil {
		return nil
	}
	return strings.Split(strings.TrimSpace(string(raw)), "\n")
}

func throwawayPath(path string) bool {
	slash := filepath.ToSlash(path)
	if strings.Contains(slash, "/.Trash/") || strings.Contains(slash, "/$Recycle.Bin/") || strings.Contains(slash, "/Volumes/Backups") {
		return true
	}
	for _, root := range []string{os.TempDir(), "/tmp/", "/private/tmp/", "/private/var/folders/"} {
		if strings.HasPrefix(path, root) {
			return true
		}
	}
	return false
}

func NewestZoteroDir(dirs []string) string {
	best := ""
	var bestAt time.Time
	for _, dir := range dirs {
		info, err := os.Stat(filepath.Join(dir, "zotero.sqlite"))
		if err != nil {
			continue
		}
		if best == "" || info.ModTime().After(bestAt) {
			best, bestAt = dir, info.ModTime()
		}
	}
	return best
}

func dataDirPref(path string) (string, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	prefs := ParsePrefsJS(string(raw))
	use, ok := prefBoolVal(prefs, "extensions.zotero.useDataDir")
	if !ok || !use {
		return "", false
	}
	return prefStringVal(prefs, "extensions.zotero.dataDir")
}

func Probe(dir string) (Summary, error) {
	var s Summary
	info, err := os.Stat(filepath.Join(dir, "zotero.sqlite"))
	if err != nil {
		return s, fmt.Errorf("importer: %s 里没有 zotero.sqlite，不是 Zotero 数据目录", dir)
	}
	db, cleanup, err := OpenSourceCopy(dir)
	if err != nil {
		return Summary{}, err
	}
	defer cleanup()

	r, err := db.Query(`SELECT version AS n FROM version WHERE schema='userdata'`)
	if err != nil || !r.Next() {
		return Summary{}, fmt.Errorf("importer: %s 里读不到 Zotero 的 userdata 版本", dir)
	}
	s.Schema = int(r.Int("n"))
	if err := checkZoteroSchema(db); err != nil {
		return Summary{}, err
	}

	counts := []struct {
		n *int
		q string
	}{
		{&s.Items, `SELECT count(*) AS n FROM items`},
		{&s.Attachments, `SELECT count(*) AS n FROM itemAttachments`},
		{&s.Notes, `SELECT count(*) AS n FROM itemNotes`},
		{&s.Annotations, `SELECT count(*) AS n FROM itemAnnotations`},
		{&s.Collections, `SELECT count(*) AS n FROM collections`},
	}
	for _, c := range counts {
		r, err := db.Query(c.q)
		if err != nil || !r.Next() {
			return Summary{}, fmt.Errorf("importer: %s 不是 Zotero 数据目录", dir)
		}
		*c.n = int(r.Int("n"))
	}

	s.Modified = info.ModTime()
	s.StorageSize = dirSize(filepath.Join(dir, "storage"))
	return s, nil
}

func checkZoteroSchema(db *store.Store) error {
	for _, t := range zoteroTables {
		r, err := db.Query(`PRAGMA table_info("` + t.name + `")`)
		if err != nil {
			return ErrZoteroTooOld
		}
		have := map[string]bool{}
		for r.Next() {
			have[r.Str("name")] = true
		}
		for _, c := range t.cols {
			if !have[c] {
				return ErrZoteroTooOld
			}
		}
	}
	return nil
}

func dirSize(dir string) int64 {
	var total int64
	filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}

func Migrate(ctx context.Context, opts MigrateOptions) (*Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(opts.ZoteroDir) == "" || strings.TrimSpace(opts.DataDir) == "" {
		return nil, errors.New("importer: 需要 ZoteroDir 和 DataDir")
	}
	dest := filepath.Clean(opts.DataDir)
	if sameOrNestedDir(opts.ZoteroDir, dest) {
		return nil, errors.New("importer: Zotero 数据目录与 Gotero 文库目录不能相同或互相包含")
	}
	if err := checkLibraryTarget(dest, opts.Replace); err != nil {
		return nil, err
	}

	parent := filepath.Dir(dest)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp(parent, ".gotero-migrate-")
	if err != nil {
		return nil, err
	}
	os.Chmod(tmp, 0o755)
	done := false
	defer func() {
		if !done {
			os.RemoveAll(tmp)
		}
	}()
	report := func(stage string, n, total int) {
		if opts.Progress != nil {
			opts.Progress(Progress{Stage: stage, Done: n, Total: total})
		}
	}

	report("读取", 0, 1)
	src, err := read(opts.ZoteroDir)
	if err != nil {
		return nil, err
	}
	report("读取", 1, 1)
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	report("写库", 0, 1)
	db, err := store.Open(filepath.Join(tmp, "gotero.db"))
	if err != nil {
		return nil, err
	}
	res, err := writeInto(db, src)
	if err != nil {
		db.Close()
		return nil, err
	}
	report("写库", 1, 1)
	if err := ctx.Err(); err != nil {
		db.Close()
		return nil, err
	}

	report("全文", 0, 1)
	if _, err := ImportFullText(db, opts.ZoteroDir); err != nil {
		db.Close()
		return nil, err
	}
	_, _ = ImportBetterBibTeX(db, opts.ZoteroDir)
	profileDir := strings.TrimSpace(opts.ProfileDir)
	if profileDir == "" {
		profileDir = DetectZoteroProfileForDataDir(opts.ZoteroDir)
	}
	res.ImportedAIConvs, res.aiConvsByFamily = importAIConversations(db, src.aiConvs, opts.ZoteroDir, profileDir)
	if erep, eerr := ImportEtherealReadingData(db, opts.ZoteroDir, profileDir); eerr == nil {
		res.ImportedReadTime = erep.ReadTimeItems
		res.ImportedProgress = erep.ProgressItems
	}
	if err := db.Close(); err != nil {
		return nil, err
	}
	report("全文", 1, 1)
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	cloned, failed, err := cloneFiles(ctx, opts.ZoteroDir, tmp, src, func(done, total int) {
		report("复制附件", done, total)
	})
	if err != nil {
		return nil, err
	}
	res.Cloned, res.CloneFailed = cloned, failed
	for _, name := range []string{"translators", "styles"} {
		if err := copyTree(ctx, filepath.Join(opts.ZoteroDir, name), filepath.Join(tmp, name)); err != nil {
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	var relaySummary ProfileSummary
	var doRelay bool
	if opts.RelayProfile {
		if profileDir != "" {
			ps, err := ProbeProfile(profileDir)
			if err != nil {
				if strings.TrimSpace(opts.ProfileDir) != "" {
					return nil, err
				}
			} else {
				relaySummary = ps
				doRelay = true
				relaySummary.Receipts = addBBTAutoExportPref(&relaySummary, src.collections, src.libraries)
			}
		}
	}

	var relayRep RelayReport
	var afterPreserve func(string) error
	keepLocal := preserveLocalState(opts.PreserveLocalState)
	var externalAI int
	if doRelay || len(opts.ExternalAI) > 0 {
		afterPreserve = func(tmpDir string) error {
			if doRelay {
				relayOpts := RelayOptions{
					ExtensionIDs:   opts.RelayExtensionIDs,
					SkipRelayPrefs: opts.SkipRelayPrefs,
					SkipRelayXPIs:  opts.SkipRelayXPIs,
				}
				var err error
				if relayRep, err = RelayProfileInto(tmpDir, relaySummary, relayOpts); err != nil {
					return err
				}
			}
			if len(opts.ExternalAI) == 0 {
				return nil
			}
			db, err := store.Open(filepath.Join(tmpDir, "gotero.db"))
			if err != nil {
				return fmt.Errorf("importer: 打开新文库写入模型配置失败：%w", err)
			}
			externalAI, err = ApplyExternalAI(db, opts.ExternalAI)
			if cerr := db.Close(); err == nil {
				err = cerr
			}
			return err
		}
	}

	backup, preserved, err := swapLibrary(dest, tmp, swapOptions{
		beforeSwap:         opts.BeforeSwap,
		preserveLocalState: keepLocal,
		afterPreserve:      afterPreserve,
	})
	if err != nil {
		return nil, err
	}
	done = true
	res.Backup = backup
	res.PreservedPrefs = preserved.Prefs
	res.PreservedExtensions = preserved.Extensions
	res.PreservedAIConvs = preserved.AIConvs
	res.RelayedPrefs = relayRep.Prefs
	res.RelayedPluginPrefs = relayRep.PluginPrefs
	res.RelayedExtensions = relayRep.Extensions
	if doRelay {
		res.Receipts = withAIReceipt(withReadingReceipt(relaySummary.Receipts, res.ImportedReadTime, res.ImportedProgress), res.aiConvsByFamily)
	}
	res.ImportedExternalAI = externalAI
	if externalAI > 0 {
		res.Receipts = append(res.Receipts, ExternalAIReceipts(opts.ExternalAI)...)
	}
	report("完成", 1, 1)
	return res, nil
}

func sameOrNestedDir(a, b string) bool {
	absA, errA := filepath.Abs(strings.TrimSpace(a))
	absB, errB := filepath.Abs(strings.TrimSpace(b))
	if errA != nil || errB != nil {
		return false
	}
	absA, absB = filepath.Clean(absA), filepath.Clean(absB)
	if samePath(absA, absB) || dirWithin(absA, absB) || dirWithin(absB, absA) {
		return true
	}
	resA := resolveExistingPrefix(absA)
	resB := resolveExistingPrefix(absB)
	return samePath(resA, resB) || dirWithin(resA, resB) || dirWithin(resB, resA)
}

func resolveExistingPrefix(p string) string {
	cur := filepath.Clean(p)
	var tail []string
	for {
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			out := filepath.Clean(resolved)
			for i := len(tail) - 1; i >= 0; i-- {
				out = filepath.Join(out, tail[i])
			}
			return out
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return filepath.Clean(p)
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}

func dirWithin(child, parent string) bool {
	if runtime.GOOS == "windows" {
		child = strings.ToLower(child)
		parent = strings.ToLower(parent)
	}
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func copyTree(ctx context.Context, src, dst string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		if isDiskFull(err) {
			return fmt.Errorf("%w: %v", ErrDiskFull, err)
		}
		return err
	}
	info, err := os.Stat(src)
	if err != nil || !info.IsDir() {
		return nil
	}
	root := src
	if resolved, rerr := filepath.EvalSymlinks(src); rerr == nil {
		root = resolved
	}
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, werr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if werr != nil {
			// Skip unreadable entries inside optional translators/styles folders
			// rather than aborting the entire migration.
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				if isDiskFull(err) {
					return fmt.Errorf("%w: %v", ErrDiskFull, err)
				}
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if err := cloneFileCtx(ctx, path, target); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if isDiskFull(err) {
				return fmt.Errorf("%w: %v", ErrDiskFull, err)
			}
			return nil
		}
		return nil
	})
}
