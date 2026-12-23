package importer

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gotero/internal/itemdata"
	"gotero/internal/store"
	"gotero/internal/sync"
)

const (
	onlinePageSize       = 100
	onlineKeyChars       = "23456789ABCDEFGHIJKLMNPQRSTUVWXYZ"
	onlineLocalLibraryID = 1
)

var onlineMaxPages = 100000

var (
	ErrOnlineAPIKey         = errors.New("importer: api key required")
	ErrOnlineDataDir        = errors.New("importer: data dir required")
	ErrOnlineInvalidKey     = errors.New("importer: api key is not valid")
	ErrOnlineNoReadAccess   = errors.New("importer: api key has no library read access")
	ErrOnlineMissingFileRef = errors.New("importer: attachment has no file reference")
	ErrOnlineForeignNext    = errors.New("importer: pagination link points to another origin")
	ErrOnlineTooManyPages   = errors.New("importer: too many pages")
	ErrOnlineUnsafePath     = errors.New("importer: unsafe path in attachment")
	ErrOnlineBadFilename    = errors.New("importer: attachment filename is not usable")
	ErrOnlineTooLarge       = errors.New("importer: attachment is too large to unpack")

	onlineMaxUnzip int64 = 4 << 30
)

type OnlineOptions struct {
	APIKey             string
	BaseURL            string
	DataDir            string
	WithFiles          bool
	Replace            bool
	PreserveLocalState *bool
	BeforeSwap         func() error
	Progress           func(Progress)
	Sleep              func(context.Context, time.Duration) error
}

type onlineFileRef struct {
	Key      string
	Filename string
	MD5      string
}

type onlinePuller struct {
	client    *sync.Client
	st        *store.Store
	lib       sync.Library
	remote    sync.Library
	base      string
	dataDir   string
	withFiles bool
	progress  func(Progress)
	res       *Result
	version   int
	files     []onlineFileRef
	badKeys   int
	maxUnzip  int64
}

func PullOnline(ctx context.Context, opts OnlineOptions) (*Result, error) {
	key := strings.TrimSpace(opts.APIKey)
	if key == "" {
		return nil, ErrOnlineAPIKey
	}
	if strings.TrimSpace(opts.DataDir) == "" {
		return nil, ErrOnlineDataDir
	}
	dest := filepath.Clean(opts.DataDir)
	if err := checkLibraryTarget(dest, opts.Replace); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(dest), ".gotero-migrate-")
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
	start := time.Now()
	base := opts.BaseURL
	if base == "" {
		base = sync.DefaultBaseURL
	}
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	client := sync.NewClient(key)
	client.BaseURL = base
	if opts.Sleep != nil {
		client.Sleep = opts.Sleep
	}

	info, err := client.GetKeyInfo(ctx, false)
	if err != nil {
		return nil, err
	}
	if info.UserID == 0 {
		return nil, ErrOnlineInvalidKey
	}
	read, files := onlineKeyAccess(info)
	if !read {
		return nil, ErrOnlineNoReadAccess
	}
	res := &Result{}
	var notices []string
	if n := onlineGroupLibraries(info); n != 0 {
		if n < 0 {
			notices = append(notices, "群组文库未导入（该 key 可访问群组）")
		} else {
			notices = append(notices, fmt.Sprintf("群组文库未导入（该 key 可访问 %d 个群组）", n))
		}
	}
	withFiles := opts.WithFiles
	if withFiles && !files {
		withFiles = false
		notices = append(notices, "该 API key 没有文件权限，附件未下载")
	}

	st, err := store.Open(filepath.Join(tmp, "gotero.db"))
	if err != nil {
		return nil, err
	}
	defer st.Close()

	p := &onlinePuller{
		client:    client,
		st:        st,
		lib:       sync.Library{Type: sync.UserLibrary, ID: onlineLocalLibraryID},
		remote:    sync.Library{Type: sync.UserLibrary, ID: info.UserID},
		base:      base,
		dataDir:   tmp,
		withFiles: withFiles,
		progress:  opts.Progress,
		res:       res,
		maxUnzip:  onlineMaxUnzip,
	}
	if err := st.Exec(`INSERT OR IGNORE INTO libraries(id,type,version) VALUES(?,?,0)`, onlineLocalLibraryID, string(sync.UserLibrary)); err != nil {
		return res, err
	}
	if err := p.pull(ctx, info.UserID); err != nil {
		return res, err
	}
	if p.badKeys > 0 {
		notices = append(notices, fmt.Sprintf("跳过 %d 个 key 不合规的对象", p.badKeys))
	}
	if err := ctx.Err(); err != nil {
		return res, err
	}
	if erep, eerr := ImportEtherealReadingData(st, "", ""); eerr == nil {
		res.ImportedReadTime = erep.ReadTimeItems
		res.ImportedProgress = erep.ProgressItems
	}
	if err := st.Close(); err != nil {
		return res, err
	}
	backup, preserved, err := swapLibrary(dest, tmp, swapOptions{
		beforeSwap:         opts.BeforeSwap,
		preserveLocalState: preserveLocalState(opts.PreserveLocalState),
	})
	if err != nil {
		return res, err
	}
	done = true
	res.Backup = backup
	res.PreservedPrefs = preserved.Prefs
	res.PreservedExtensions = preserved.Extensions
	res.Duration = time.Since(start)
	res.Notice = strings.Join(notices, "；")
	return res, nil
}

func onlineValidKey(key string) bool {
	if len(key) != 8 {
		return false
	}
	for _, r := range key {
		if !strings.ContainsRune(onlineKeyChars, r) {
			return false
		}
	}
	return true
}

func onlineSafeName(name string) (string, bool) {
	base := filepath.Base(name)
	switch base {
	case "", ".", "..", string(filepath.Separator):
		return "", false
	}
	return base, true
}

func onlineKeyAccess(info *sync.KeyInfo) (read, files bool) {
	if info == nil {
		return false, false
	}
	user, _ := info.Access["user"].(map[string]any)
	if user == nil {
		return false, false
	}
	return onlineBool(user["library"]), onlineBool(user["files"])
}

func onlineGroupLibraries(info *sync.KeyInfo) int {
	if info == nil {
		return 0
	}
	groups, _ := info.Access["groups"].(map[string]any)
	if len(groups) == 0 {
		return 0
	}
	if _, ok := groups["all"]; ok {
		return -1
	}
	return len(groups)
}

func onlineBool(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case json.Number:
		n, _ := x.Int64()
		return n != 0
	case float64:
		return x != 0
	case string:
		return x == "1" || strings.EqualFold(x, "true")
	}
	return false
}

func (p *onlinePuller) pull(ctx context.Context, userID int64) error {
	prefix := "users/" + strconv.FormatInt(userID, 10) + "/"
	if err := p.page(ctx, prefix+"collections", onlineQuery(false), "collections", func(objs []sync.RemoteObject) error {
		for _, obj := range objs {
			if err := p.put(ctx, sync.TypeCollection, obj); err != nil {
				return err
			}
			if onlineValidKey(obj.Key) {
				p.res.Collections++
			}
		}
		return nil
	}); err != nil {
		return err
	}
	if err := p.page(ctx, prefix+"searches", onlineQuery(false), "searches", func(objs []sync.RemoteObject) error {
		for _, obj := range objs {
			if err := p.put(ctx, sync.TypeSearch, obj); err != nil {
				return err
			}
			if onlineValidKey(obj.Key) {
				p.res.SavedSearch++
			}
		}
		return nil
	}); err != nil {
		return err
	}
	if err := p.page(ctx, prefix+"items", onlineQuery(true), "items", func(objs []sync.RemoteObject) error {
		return p.putItems(ctx, objs)
	}); err != nil {
		return err
	}
	if p.withFiles {
		if err := p.pullFiles(ctx); err != nil {
			return err
		}
	}
	if p.version > 0 {
		if err := p.st.SetLibraryVersion(ctx, p.lib, p.version); err != nil {
			return err
		}
	}
	return nil
}

func onlineQuery(trashed bool) url.Values {
	q := url.Values{"limit": {strconv.Itoa(onlinePageSize)}, "format": {"json"}}
	if trashed {
		q.Set("includeTrashed", "1")
	}
	return q
}

func (p *onlinePuller) page(ctx context.Context, path string, q url.Values, stage string, handle func([]sync.RemoteObject) error) error {
	rawURL := p.base + strings.TrimPrefix(path, "/")
	if len(q) > 0 {
		rawURL += "?" + q.Encode()
	}
	var done, total int64
	for pages := 0; ; pages++ {
		if pages >= onlineMaxPages {
			return ErrOnlineTooManyPages
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		resp, err := p.client.Do(ctx, http.MethodGet, rawURL, sync.RequestOptions{})
		if err != nil {
			return err
		}
		if total == 0 {
			if n, err := strconv.ParseInt(strings.TrimSpace(resp.Header.Get("Total-Results")), 10, 64); err == nil {
				total = n
			}
		}
		if v, err := resp.LastModifiedVersion(); err == nil && v > p.version {
			p.version = v
		}
		var objs []sync.RemoteObject
		if err := resp.JSON(&objs); err != nil {
			return err
		}
		if err := handle(objs); err != nil {
			return err
		}
		done += int64(len(objs))
		p.report(stage, done, total)
		next := onlineNextLink(resp.Header.Get("Link"))
		if next == "" {
			break
		}
		if err := onlineSameOrigin(p.base, next); err != nil {
			return err
		}
		rawURL = next
	}
	if total == 0 {
		p.report(stage, done, done)
	}
	return nil
}

func onlineNextLink(link string) string {
	for _, part := range strings.Split(link, ",") {
		part = strings.TrimSpace(part)
		if !strings.Contains(part, `rel="next"`) {
			continue
		}
		open := strings.Index(part, "<")
		end := strings.Index(part, ">")
		if open >= 0 && end > open {
			return part[open+1 : end]
		}
	}
	return ""
}

func onlineSameOrigin(base, raw string) error {
	b, err := url.Parse(base)
	if err != nil {
		return err
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrOnlineForeignNext, raw)
	}
	if u.Scheme == "" || u.Host == "" {
		return fmt.Errorf("%w: %s", ErrOnlineForeignNext, raw)
	}
	if !strings.EqualFold(u.Scheme, b.Scheme) || !strings.EqualFold(u.Host, b.Host) {
		return fmt.Errorf("%w: %s", ErrOnlineForeignNext, raw)
	}
	return nil
}

func (p *onlinePuller) put(ctx context.Context, typ sync.ObjectType, obj sync.RemoteObject) error {
	if !onlineValidKey(obj.Key) {
		p.badKeys++
		return nil
	}
	return p.putObject(ctx, typ, obj)
}

func (p *onlinePuller) putObject(ctx context.Context, typ sync.ObjectType, obj sync.RemoteObject) error {
	data := obj.Data
	if data == nil {
		data = map[string]any{}
	}
	return p.st.PutObject(ctx, p.lib, typ, &sync.Object{
		Key:     obj.Key,
		Version: obj.Version,
		Synced:  true,
		Data:    data,
	})
}

func (p *onlinePuller) putItems(ctx context.Context, objs []sync.RemoteObject) error {
	for _, obj := range objs {
		if !onlineValidKey(obj.Key) {
			p.badKeys++
			continue
		}
		rec := itemdata.Parse(obj.Data)
		switch rec.Type {
		case "note":
			p.res.Notes++
		case "annotation":
			p.res.Annotations++
		case "attachment":
			p.res.Attachments++
		default:
			p.res.Items++
		}
		p.res.Fields += len(rec.Fields)
		p.res.Creators += len(rec.Creators)
		p.res.Tags += len(rec.Tags)
		for _, list := range rec.Relations {
			p.res.Relations += len(list)
		}
		if p.withFiles && sync.IsFileAttachment(obj.Data) {
			name := rec.Attachment.Filename
			if name == "" {
				name = itemdata.String(obj.Data["title"])
			}
			if name != "" {
				p.files = append(p.files, onlineFileRef{Key: obj.Key, Filename: name, MD5: rec.Attachment.MD5})
			}
		}
		if err := p.putObject(ctx, sync.TypeItem, obj); err != nil {
			return err
		}
	}
	return nil
}

func (p *onlinePuller) pullFiles(ctx context.Context) error {
	total := int64(len(p.files))
	for i, ref := range p.files {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := p.saveFile(ctx, ref); err != nil {
			if isDiskFull(err) {
				return err
			}
			p.res.CloneFailed++
		} else {
			p.res.Cloned++
		}
		p.report("files", int64(i+1), total)
	}
	return nil
}

func (p *onlinePuller) saveFile(ctx context.Context, ref onlineFileRef) error {
	name, ok := onlineSafeName(ref.Filename)
	if !ok {
		return ErrOnlineBadFilename
	}
	if !onlineValidKey(ref.Key) {
		return fmt.Errorf("importer: invalid attachment key %q", ref.Key)
	}
	dl, err := p.client.GetFileDownload(ctx, p.remote, ref.Key)
	if err != nil {
		return err
	}
	if dl == nil {
		return ErrOnlineMissingFileRef
	}
	tmp, rawSum, err := p.fetchToTemp(ctx, dl)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	if dl.Compressed {
		return p.saveSnapshot(ref, name, dl, tmp, rawSum)
	}
	if want := onlineFirstMD5(dl.MD5, ref.MD5); want != "" && !strings.EqualFold(rawSum, want) {
		return fmt.Errorf("importer: md5 mismatch for %s", ref.Key)
	}
	dir := filepath.Join(p.dataDir, "storage", ref.Key)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, name))
}

func (p *onlinePuller) fetchToTemp(ctx context.Context, dl *sync.FileDownload) (string, string, error) {
	var body io.ReadCloser
	switch {
	case len(dl.Data) > 0:
		body = io.NopCloser(bytes.NewReader(dl.Data))
	case dl.URL != "":
		var err error
		body, err = p.client.DownloadContent(ctx, dl.URL)
		if err != nil {
			return "", "", err
		}
	default:
		return "", "", ErrOnlineMissingFileRef
	}
	defer body.Close()
	out, err := os.CreateTemp(p.dataDir, ".gotero-dl-*")
	if err != nil {
		return "", "", err
	}
	h := md5.New()
	_, copyErr := io.Copy(io.MultiWriter(out, h), body)
	closeErr := out.Close()
	if copyErr != nil {
		os.Remove(out.Name())
		return "", "", copyErr
	}
	if closeErr != nil {
		os.Remove(out.Name())
		return "", "", closeErr
	}
	return out.Name(), hex.EncodeToString(h.Sum(nil)), nil
}

func (p *onlinePuller) saveSnapshot(ref onlineFileRef, name string, dl *sync.FileDownload, tmp, rawSum string) error {
	zr, err := zip.OpenReader(tmp)
	if err != nil {
		return err
	}
	defer zr.Close()
	var total int64
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		total += int64(f.UncompressedSize64)
		if total > p.maxUnzip {
			return ErrOnlineTooLarge
		}
	}
	dir, err := os.MkdirTemp(p.dataDir, ".gotero-unzip-*")
	if err != nil {
		return err
	}
	keep := false
	defer func() {
		if !keep {
			os.RemoveAll(dir)
		}
	}()
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if !filepath.IsLocal(f.Name) {
			return fmt.Errorf("%w: %q", ErrOnlineUnsafePath, f.Name)
		}
		dst := filepath.Join(dir, f.Name)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.Create(dst)
		if err != nil {
			rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		rc.Close()
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	if !onlineSnapshotValid(ref, dl, dir, name, rawSum) {
		return fmt.Errorf("importer: md5 mismatch for %s", ref.Key)
	}
	if err := os.MkdirAll(filepath.Join(p.dataDir, "storage"), 0o755); err != nil {
		return err
	}
	target := filepath.Join(p.dataDir, "storage", ref.Key)
	if _, err := os.Stat(target); err == nil {
		return fmt.Errorf("importer: attachment %s already unpacked", ref.Key)
	}
	if err := os.Rename(dir, target); err != nil {
		return err
	}
	keep = true
	return nil
}

func onlineSnapshotValid(ref onlineFileRef, dl *sync.FileDownload, dir, name, rawSum string) bool {
	if ref.MD5 != "" {
		for _, candidate := range []string{name, filepath.Base(ref.Filename)} {
			if sum, ok := onlineFileMD5(filepath.Join(dir, candidate)); ok && strings.EqualFold(sum, ref.MD5) {
				return true
			}
		}
	}
	if dl.MD5 != "" && strings.EqualFold(rawSum, dl.MD5) {
		return true
	}
	return dl.MD5 == "" && ref.MD5 == ""
}

func onlineFirstMD5(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.ToLower(strings.TrimSpace(v))
		}
	}
	return ""
}

func onlineFileMD5(path string) (string, bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	h := md5.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", false
	}
	return hex.EncodeToString(h.Sum(nil)), true
}

func (p *onlinePuller) report(stage string, done, total int64) {
	if p.progress == nil {
		return
	}
	p.progress(Progress{Stage: stage, Done: int(done), Total: int(total)})
}
