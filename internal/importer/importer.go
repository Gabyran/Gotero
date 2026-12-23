package importer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"gotero/internal/store"
	"gotero/model"
	"gotero/tokenize"
)

type Options struct {
	ZoteroDir          string
	DataDir            string
	Fresh              bool
	SkipFiles          bool
	PreserveLocalState *bool
}

type Result struct {
	Backup              string
	Items               int
	Notes               int
	Annotations         int
	Attachments         int
	Collections         int
	Tags                int
	Creators            int
	Fields              int
	Relations           int
	SavedSearch         int
	Deleted             int
	Cloned              int
	CloneFailed         int
	PreservedPrefs      int
	PreservedExtensions int
	RelayedPrefs        int
	RelayedPluginPrefs  int
	RelayedExtensions   int
	ImportedReadTime    int
	ImportedProgress    int
	ImportedAIConvs     int
	ImportedExternalAI  int
	PreservedAIConvs    int
	aiConvsByFamily     map[string]int
	Notice              string
	Duration            time.Duration
	Receipts            []PluginReceipt
}

type srcData struct {
	items         []model.Item
	notes         []model.Note
	annotations   []model.Annotation
	attachments   []model.Attachment
	collections   []model.Collection
	relations     []model.Relation
	saved         []model.SavedSearch
	libraries     []model.Library
	deleted       []model.Deleted
	tags          map[int64][]string
	tagTypes      map[int64]map[string]int
	settings      []syncedSetting
	fields        map[int64][]model.Field
	creators      map[int64][]model.Creator
	members       map[int64][]int64
	lastProcessed map[int64]int64
	aiConvs       []llmConversation
}

type syncedSetting struct {
	Library int
	Key     string
	Value   any
	Version int
	Synced  bool
}

func Run(opts Options) (*Result, error) {
	start := time.Now()
	src, err := read(opts.ZoteroDir)
	if err != nil {
		return nil, err
	}
	dest := filepath.Join(opts.DataDir, "gotero.db")
	var preserved []prefPair
	if opts.Fresh && preserveLocalState(opts.PreserveLocalState) {
		preserved, _ = readPreservablePrefs(dest)
	}
	if opts.Fresh {
		for _, suffix := range []string{"", "-wal", "-shm"} {
			os.Remove(dest + suffix)
		}
	}
	if err := os.MkdirAll(opts.DataDir, 0o755); err != nil {
		return nil, err
	}
	db, err := store.Open(dest)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	res, err := writeInto(db, src)
	if err != nil {
		return nil, err
	}
	runProfile := DetectZoteroProfileForDataDir(opts.ZoteroDir)
	res.ImportedAIConvs, res.aiConvsByFamily = importAIConversations(db, src.aiConvs, opts.ZoteroDir, runProfile)
	if erep, eerr := ImportEtherealReadingData(db, opts.ZoteroDir, runProfile); eerr == nil {
		res.ImportedReadTime = erep.ReadTimeItems
		res.ImportedProgress = erep.ProgressItems
	}
	if len(preserved) > 0 {
		if err := writePreservedPrefs(db, preserved); err != nil {
			return nil, err
		}
		res.PreservedPrefs = len(preserved)
	}

	cloned, failed := 0, 0
	if !opts.SkipFiles {
		cloned, failed, _ = cloneFiles(context.Background(), opts.ZoteroDir, opts.DataDir, src, nil)
	}
	res.Cloned, res.CloneFailed = cloned, failed
	res.Duration = time.Since(start)
	return res, nil
}

func writeInto(db *store.Store, src *srcData) (*Result, error) {
	res := &Result{
		Items: len(src.items), Notes: len(src.notes), Annotations: len(src.annotations),
		Attachments: len(src.attachments), Collections: len(src.collections),
		Relations: len(src.relations), SavedSearch: len(src.saved), Deleted: len(src.deleted),
	}
	for _, f := range src.fields {
		res.Fields += len(f)
	}
	for _, c := range src.creators {
		res.Creators += len(c)
	}
	for _, t := range src.tags {
		res.Tags += len(t)
	}

	var stmts []store.Stmt
	add := func(sql string, args ...any) { stmts = append(stmts, store.Stmt{SQL: sql, Args: args}) }

	add(`INSERT OR REPLACE INTO meta(k,v) VALUES('schema_version',?)`, ZoteroSchema)
	add(`INSERT OR REPLACE INTO meta(k,v) VALUES('imported_at',?)`, time.Now().UTC().Format(time.RFC3339))
	add(`INSERT OR REPLACE INTO meta(k,v) VALUES('source','zotero')`)

	for _, l := range src.libraries {
		add(`INSERT OR REPLACE INTO libraries(id,type,version) VALUES(?,?,?)`, l.ID, l.Type, l.Version)
	}

	bodies := make(map[int64][]string, len(src.items))
	itemKeys := make(map[int64]string, len(src.items))
	seenItem := make(map[int64]bool, len(src.items))
	for _, it := range src.items {
		if seenItem[it.ID] {
			continue
		}
		seenItem[it.ID] = true
		itemKeys[it.ID] = it.Key
		add(`INSERT OR IGNORE INTO items(id,key,library,type,parent,version,synced,deleted,added,modified,title,creators_sort,date,listable) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			it.ID, it.Key, it.Library, it.Type, it.ParentID, it.Version, it.Synced, boolInt(it.Deleted), it.DateAdded.Format("2006-01-02 15:04:05"), it.DateModified.Format("2006-01-02 15:04:05"), it.Title, creatorsSort(it.Creators), fieldValue(src.fields[it.ID], "date"), boolInt(!isAux(it.Type) || (it.Type == "note" || it.Type == "attachment") && it.ParentID == 0))
		bodies[it.ID] = []string{it.Title}
		for _, c := range it.Creators {
			bodies[it.ID] = append(bodies[it.ID], c.Display())
		}
		bodies[it.ID] = append(bodies[it.ID], it.Tags...)
		for _, f := range src.fields[it.ID] {
			add(`INSERT OR REPLACE INTO fields(item,name,val,val_fold) VALUES(?,?,?,?)`, it.ID, f.Name, f.Value, store.Fold(f.Value))
			if f.Name != "title" && f.Name != "date" {
				bodies[it.ID] = append(bodies[it.ID], f.Value)
			}
		}
		for ord, c := range src.creators[it.ID] {
			add(`INSERT OR REPLACE INTO creators(item,ord,first,last,mode,role,last_fold,first_fold) VALUES(?,?,?,?,?,?,?,?)`, it.ID, ord, c.First, c.Last, c.Mode, c.Role, store.Fold(c.Last), store.Fold(c.First))
		}
		for _, t := range src.tags[it.ID] {
			add(`INSERT OR IGNORE INTO tags(item,name,type) VALUES(?,?,?)`, it.ID, t, src.tagTypes[it.ID][t])
		}
	}

	for _, cl := range src.collections {
		add(`INSERT OR REPLACE INTO collections(id,key,library,name,parent,version,synced) VALUES(?,?,?,?,?,?,?)`, cl.ID, cl.Key, cl.Library, cl.Name, cl.ParentID, cl.Version, cl.Synced)
		for _, id := range cl.Items {
			add(`INSERT OR IGNORE INTO collection_items(coll,item,ord) VALUES(?,?,0)`, cl.ID, id)
		}
	}

	for _, n := range src.notes {
		add(`INSERT OR REPLACE INTO notes(item,parent,title,html) VALUES(?,?,?,?)`, n.ItemID, n.ParentID, n.Title, n.HTML)
		text := StripHTML(n.HTML)
		if n.ParentID != 0 {
			bodies[n.ParentID] = append(bodies[n.ParentID], n.Title, text)
		} else {
			bodies[n.ItemID] = append(bodies[n.ItemID], n.Title, text)
		}
	}

	attParent := map[int64]int64{}
	for _, a := range src.attachments {
		add(`INSERT OR REPLACE INTO attachments(item,parent,link_mode,content_type,path,sync_state,hash,mtime) VALUES(?,?,?,?,?,?,?,?)`,
			a.ItemID, a.ParentID, a.LinkMode, a.ContentType, a.Path, a.SyncState, a.Hash, a.ModTime)
		attParent[a.ItemID] = a.ParentID
		if a.ParentID != 0 {
			bodies[a.ParentID] = append(bodies[a.ParentID], filepath.Base(strings.TrimPrefix(a.Path, "storage:")))
		}
	}

	for _, a := range src.attachments {
		seconds, ok := src.lastProcessed[a.ItemID]
		if !ok || seconds <= 0 {
			continue
		}
		key := itemKeys[a.ItemID]
		if key == "" {
			continue
		}
		add(`INSERT OR REPLACE INTO prefs(k,v) VALUES(?,?)`, store.ImportedAnnotationsMarker(key), strconv.FormatInt(seconds*1000, 10))
	}

	for _, a := range src.annotations {
		add(`INSERT OR REPLACE INTO annotations(item,parent,type,author,text,comment,color,page,sort,position,external) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
			a.ItemID, a.ParentID, a.Type, a.Author, a.Text, a.Comment, a.Color, a.Page, a.Sort, a.Position, a.External)
		if parent, ok := attParent[a.ParentID]; ok && parent != 0 {
			bodies[parent] = append(bodies[parent], a.Text, a.Comment)
		}
	}

	for _, r := range src.relations {
		add(`INSERT OR IGNORE INTO relations(item,predicate,object) VALUES(?,?,?)`, r.ItemID, r.Predicate, r.Object)
	}
	for _, ss := range src.saved {
		add(`INSERT OR REPLACE INTO saved_searches(id,key,library,name,version,synced) VALUES(?,?,?,?,?,?)`, ss.ID, ss.Key, 1, ss.Name, ss.Version, ss.Synced)
		for i, c := range ss.Cond {
			add(`INSERT OR REPLACE INTO saved_search_conditions(search,ord,condition,operator,value) VALUES(?,?,?,?,?)`, ss.ID, i, c.Condition, c.Operator, c.Value)
		}
	}
	for _, d := range src.deleted {
		add(`INSERT OR IGNORE INTO deleted(object,id,key,date) VALUES(?,?,?,?)`, d.ObjectType, d.ID, d.Key, d.Date.Format("2006-01-02 15:04:05"))
	}

	ids := make([]int64, 0, len(bodies))
	for id := range bodies {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(a, b int) bool { return ids[a] < ids[b] })
	for _, id := range ids {
		text := strings.Join(bodies[id], " ")
		text = strings.Join(strings.Fields(text), " ")
		add(`INSERT OR REPLACE INTO bodies(item,text) VALUES(?,?)`, id, text)
	}

	seenSearch := make(map[int64]bool, len(src.items))
	for _, it := range src.items {
		if seenSearch[it.ID] {
			continue
		}
		seenSearch[it.ID] = true
		add(`INSERT INTO search(rowid,title,creators,body) VALUES(?,?,?,?)`, it.ID,
			tokenize.Index(it.Title), tokenize.Index(creatorsSort(it.Creators)),
			tokenize.Index(strings.Join(bodies[it.ID], " ")))
	}

	if err := writeChunks(db, stmts, 4000); err != nil {
		return nil, err
	}
	for _, set := range src.settings {
		if err := db.ImportSetting(set.Library, set.Key, set.Value, set.Version, set.Synced); err != nil {
			return nil, err
		}
	}
	if err := db.Exec(`PRAGMA optimize`); err != nil {
		return nil, err
	}

	return res, nil
}

func isAux(t string) bool {
	return t == "annotation" || t == "attachment" || t == "note"
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func creatorsSort(cs []model.Creator) string {
	parts := make([]string, 0, len(cs))
	for _, c := range cs {
		if c.Mode == 1 || c.First == "" {
			parts = append(parts, c.Last)
		} else {
			parts = append(parts, c.Last+" "+c.First)
		}
	}
	return strings.Join(parts, "; ")
}

func writeChunks(db *store.Store, stmts []store.Stmt, size int) error {
	for i := 0; i < len(stmts); i += size {
		end := i + size
		if end > len(stmts) {
			end = len(stmts)
		}
		if err := db.Batch(stmts[i:end]); err != nil {
			return fmt.Errorf("write %d-%d: %w", i, end, err)
		}
	}
	return nil
}

var (
	ErrDiskFull = errors.New("importer: 磁盘空间不足")
	cloneFunc   = cloneFileCtx
)

type cloneTarget struct {
	src string
	dst string
}

func cloneFiles(ctx context.Context, zoteroDir, dataDir string, src *srcData, progress func(done, total int)) (int, int, error) {
	if err := ctx.Err(); err != nil {
		return 0, 0, err
	}
	dstRoot := filepath.Join(dataDir, "storage")
	if err := os.MkdirAll(dstRoot, 0o755); err != nil {
		if isDiskFull(err) {
			return 0, 0, fmt.Errorf("%w: %v", ErrDiskFull, err)
		}
		return 0, 0, err
	}
	targets, failed := cloneTargets(zoteroDir, dstRoot, src)
	total := len(targets)
	if progress != nil {
		progress(0, total)
	}
	cloned := 0
	for i, t := range targets {
		if err := ctx.Err(); err != nil {
			return cloned, failed, err
		}
		if err := os.MkdirAll(filepath.Dir(t.dst), 0o755); err != nil {
			if isDiskFull(err) {
				return cloned, failed, fmt.Errorf("%w: %v", ErrDiskFull, err)
			}
			failed++
			if progress != nil {
				progress(i+1, total)
			}
			continue
		}
		switch _, err := os.Stat(t.dst); err {
		case nil:
			cloned++
		default:
			if err := cloneFunc(ctx, t.src, t.dst); err != nil {
				if ctx.Err() != nil {
					return cloned, failed, ctx.Err()
				}
				if isDiskFull(err) {
					return cloned, failed, fmt.Errorf("%w: %v", ErrDiskFull, err)
				}
				failed++
			} else {
				cloned++
			}
		}
		if progress != nil {
			progress(i+1, total)
		}
	}
	return cloned, failed, nil
}

func cloneTargets(zoteroDir, dstRoot string, src *srcData) ([]cloneTarget, int) {
	failed := 0
	seen := map[string]bool{}
	claimed := map[string]bool{}
	keys := make(map[int64]string, len(src.items))
	for _, it := range src.items {
		keys[it.ID] = it.Key
	}
	var out []cloneTarget
	var dirs []string
	dirSeen := map[string]bool{}
	for _, a := range src.attachments {
		if !strings.HasPrefix(a.Path, "storage:") {
			continue
		}
		name := strings.TrimPrefix(a.Path, "storage:")
		if name == "" {
			continue
		}
		key := keys[a.ItemID]
		if key == "" {
			continue
		}
		dir := filepath.Join(zoteroDir, "storage", key)
		if !dirSeen[key] {
			dirSeen[key] = true
			dirs = append(dirs, dir)
		}
		srcPath := filepath.Join(dir, name)
		if _, err := os.Stat(srcPath); err != nil {
			found, ok := findStorageFileByHash(dir, a.Hash)
			if !ok {
				failed++
				continue
			}
			srcPath = found
		}
		dstPath := filepath.Join(dstRoot, key, name)
		claimed[srcPath] = true
		if !seen[dstPath] {
			seen[dstPath] = true
			out = append(out, cloneTarget{src: srcPath, dst: dstPath})
		}
	}
	for _, dir := range dirs {
		key := filepath.Base(dir)
		filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() || !d.Type().IsRegular() {
				return nil
			}
			if isZoteroMetaFile(d.Name()) || claimed[path] {
				return nil
			}
			rel, err := filepath.Rel(dir, path)
			if err != nil {
				return nil
			}
			dstPath := filepath.Join(dstRoot, key, rel)
			if seen[dstPath] {
				return nil
			}
			seen[dstPath] = true
			out = append(out, cloneTarget{src: path, dst: dstPath})
			return nil
		})
	}
	return out, failed
}

func isZoteroMetaFile(name string) bool {
	return name == ".DS_Store" || strings.HasPrefix(name, ".zotero-")
}

func cloneFile(src, dst string) error {
	return cloneFileCtx(context.Background(), src, dst)
}

func cloneFileCtx(ctx context.Context, src, dst string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if runtime.GOOS == "darwin" {
		if err := exec.CommandContext(ctx, "cp", "-c", src, dst).Run(); err == nil {
			return nil
		}
	}
	if err := ctx.Err(); err != nil {
		os.Remove(dst)
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	buf := make([]byte, 1<<20)
	for {
		if err := ctx.Err(); err != nil {
			out.Close()
			os.Remove(dst)
			return err
		}
		n, rerr := in.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				out.Close()
				os.Remove(dst)
				return werr
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			out.Close()
			os.Remove(dst)
			return rerr
		}
	}
	if err := out.Close(); err != nil {
		os.Remove(dst)
		return err
	}
	return nil
}

func fieldValue(fields []model.Field, name string) string {
	for _, f := range fields {
		if f.Name == name {
			return f.Value
		}
	}
	return ""
}

const ZoteroSchema = "zotero-10"
