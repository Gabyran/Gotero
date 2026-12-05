package sync

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

var ErrFileConflict = errors.New("sync: file changed remotely (412)")

type FileMode string

const (
	FileModeZotero FileMode = "zotero"
	FileModeWebDAV FileMode = "webdav"
)

type FileReport struct {
	Uploaded   int
	Downloaded int
	Skipped    int
	Failed     int
}

type FileSyncer struct {
	Client *Client
	Store  Store
	Files  FileStorage
	Mode   FileMode
	WebDAV *WebDAVClient
	Remote RemoteStorage
	Status func(Status)
	Now    func() time.Time
}

func (f *FileSyncer) remote() RemoteStorage {
	if f.Remote != nil {
		return f.Remote
	}
	return WebDAVRemote(f.WebDAV)
}

func (f *FileSyncer) mode() FileMode {
	if f.Mode == "" {
		return FileModeZotero
	}
	return f.Mode
}

func (f *FileSyncer) now() time.Time {
	if f.Now != nil {
		return f.Now()
	}
	return time.Now()
}

func (f *FileSyncer) status(msg string) {
	if f.Status != nil {
		f.Status(Status{Phase: PhaseFiles, Message: msg})
	}
}

func (f *FileSyncer) Sync(ctx context.Context, lib Library) (*FileReport, error) {
	if f.mode() == FileModeWebDAV {
		if f.Store == nil || f.Files == nil || f.remote() == nil {
			return nil, errors.New("sync: store, file storage and webdav client required")
		}
	} else if f.Client == nil || f.Store == nil || f.Files == nil {
		return nil, errors.New("sync: client, store and file storage required")
	}
	report := &FileReport{}
	items, err := f.Store.ListObjects(ctx, lib, TypeItem)
	if err != nil {
		return report, err
	}
	webdavEnsured := false
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		if boolField(item.Data, "deleted") {
			continue
		}
		info, ok := GetAttachmentInfo(item.Data)
		if !ok {
			continue
		}
		if err := f.syncFile(ctx, lib, item, info, report, &webdavEnsured); err != nil {
			if errors.Is(err, ErrFileConflict) {
				return report, err
			}
			report.Failed++
			continue
		}
	}
	return report, nil
}

func (f *FileSyncer) syncFile(ctx context.Context, lib Library, item *Object, info AttachmentInfo, report *FileReport, webdavEnsured *bool) error {
	stat, err := f.Files.Stat(ctx, item.Key)
	if err != nil {
		return err
	}
	remoteMD5 := info.MD5
	remoteMTime := info.MTime
	if f.mode() == FileModeWebDAV {
		mtime, hash, ok, err := f.remote().Properties(ctx, item.Key)
		if err != nil {
			return err
		}
		if ok {
			remoteMD5 = hash
			remoteMTime = mtime
		} else if stat.Exists {
			// Local Store.AddAttachment pre-populates local md5/mtime before the
			// file has ever been uploaded to WebDAV; absent .prop means upload.
			remoteMD5 = ""
			remoteMTime = 0
		}
	}

	if !stat.Exists {
		if remoteMD5 == "" && remoteMTime == 0 {
			report.Skipped++
			return nil
		}
		return f.download(ctx, lib, item, remoteMD5, remoteMTime, report)
	}

	if (remoteMD5 == "" || remoteMTime == 0) && f.mode() == FileModeZotero {
		if dl, err := f.Client.GetFileDownload(ctx, lib, item.Key); err == nil && dl != nil {
			if remoteMD5 == "" {
				remoteMD5 = dl.MD5
			}
			if remoteMTime == 0 {
				remoteMTime = dl.MTime
			}
		}
	}

	localMD5 := ""
	if remoteMTime != 0 && stat.ModTime == remoteMTime {
		report.Skipped++
		return nil
	}
	localMD5, err = f.hashLocal(ctx, item.Key)
	if err != nil {
		return err
	}
	if remoteMD5 != "" && localMD5 == remoteMD5 {
		if remoteMTime != 0 && stat.ModTime != remoteMTime {
			if err := f.Files.SetModTime(ctx, item.Key, remoteMTime); err != nil {
				return err
			}
		}
		report.Skipped++
		return nil
	}
	if remoteMD5 == "" && remoteMTime == 0 {
		return f.upload(ctx, lib, item, info, localMD5, stat, report, webdavEnsured)
	}
	if remoteMTime != 0 && stat.ModTime > remoteMTime {
		return f.upload(ctx, lib, item, info, localMD5, stat, report, webdavEnsured)
	}
	return f.download(ctx, lib, item, remoteMD5, remoteMTime, report)
}

func (f *FileSyncer) hashLocal(ctx context.Context, key string) (string, error) {
	r, err := f.Files.Open(ctx, key)
	if err != nil {
		return "", err
	}
	defer r.Close()
	h := md5.New()
	if _, err := io.Copy(h, r); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (f *FileSyncer) upload(ctx context.Context, lib Library, item *Object, info AttachmentInfo, localMD5 string, stat FileInfo, report *FileReport, webdavEnsured *bool) error {
	if f.mode() == FileModeWebDAV {
		if webdavEnsured != nil && !*webdavEnsured {
			if err := f.remote().EnsureRoot(ctx); err != nil {
				return err
			}
			*webdavEnsured = true
		}
		if err := f.uploadWebDAV(ctx, lib, item, info, localMD5, stat); err != nil {
			return err
		}
		report.Uploaded++
		return nil
	}
	f.status("uploading file " + item.Key)
	mtime := stat.ModTime
	if mtime == 0 {
		mtime = f.now().UnixMilli()
	}
	ifMatch := info.MD5
	auth, err := f.Client.AuthorizeUpload(ctx, lib, item.Key, FileUploadRequest{
		MD5:      localMD5,
		Filename: info.Filename,
		FileSize: stat.Size,
		MTime:    mtime,
		IfMatch:  ifMatch,
	})
	if err != nil {
		if errors.Is(err, ErrPrecondition) {
			return f.handleUploadConflict(ctx, lib, item, localMD5, report)
		}
		return err
	}
	if auth.Exists {
		return f.applyFileMetadata(ctx, lib, item, localMD5, mtime, auth.LibraryVersion)
	}
	reader, err := f.Files.Open(ctx, item.Key)
	if err != nil {
		return err
	}
	defer reader.Close()
	if err := f.Client.UploadToStorage(ctx, auth.URL, auth.ContentType, auth.Prefix, auth.Suffix, reader); err != nil {
		return err
	}
	version, err := f.Client.RegisterUpload(ctx, lib, item.Key, auth.UploadKey, ifMatch)
	if err != nil {
		return err
	}
	report.Uploaded++
	return f.applyFileMetadata(ctx, lib, item, localMD5, mtime, version)
}

func (f *FileSyncer) handleUploadConflict(ctx context.Context, lib Library, item *Object, localMD5 string, report *FileReport) error {
	remote, err := f.Client.GetItem(ctx, lib, item.Key)
	if err != nil {
		return err
	}
	if remote == nil {
		return ErrFileConflict
	}
	remoteInfo, _ := GetAttachmentInfo(remote.Data)
	if remoteInfo.MD5 == localMD5 {
		data := item.Data
		data["md5"] = remoteInfo.MD5
		data["mtime"] = remoteInfo.MTime
		data["version"] = remote.Version
		item.Version = remote.Version
		item.Synced = true
		report.Skipped++
		return f.Store.PutObject(ctx, lib, TypeItem, item)
	}
	return ErrFileConflict
}

func (f *FileSyncer) applyFileMetadata(ctx context.Context, lib Library, item *Object, md5hex string, mtime int64, version int) error {
	data := item.Data
	if data == nil {
		data = map[string]any{}
	}
	data["md5"] = md5hex
	data["mtime"] = mtime
	if version > 0 {
		data["version"] = version
		item.Version = version
		item.Synced = true
		if err := f.Store.SetLibraryVersion(ctx, lib, version); err != nil {
			return err
		}
	}
	item.Data = data
	return f.Store.PutObject(ctx, lib, TypeItem, item)
}

func (f *FileSyncer) download(ctx context.Context, lib Library, item *Object, remoteMD5 string, remoteMTime int64, report *FileReport) error {
	if f.mode() == FileModeWebDAV {
		if err := f.downloadWebDAV(ctx, item, remoteMD5, remoteMTime); err != nil {
			return err
		}
		report.Downloaded++
		return nil
	}
	f.status("downloading file " + item.Key)
	dl, err := f.Client.GetFileDownload(ctx, lib, item.Key)
	if err != nil {
		return err
	}
	if dl == nil {
		report.Skipped++
		return nil
	}
	for attempt := 0; attempt < 2; attempt++ {
		var body io.ReadCloser
		if len(dl.Data) > 0 {
			body = io.NopCloser(bytes.NewReader(dl.Data))
		} else {
			body, err = f.Client.DownloadContent(ctx, dl.URL)
			if err != nil {
				return err
			}
		}
		var src io.Reader = body
		if dl.Compressed {
			raw, readErr := io.ReadAll(body)
			body.Close()
			if readErr != nil {
				return readErr
			}
			unzipped, zipErr := unzipFirst(raw)
			if zipErr != nil {
				return zipErr
			}
			src = bytes.NewReader(unzipped)
		}
		w, err := f.Files.Create(ctx, item.Key)
		if err != nil {
			body.Close()
			return err
		}
		h := md5.New()
		_, copyErr := io.Copy(io.MultiWriter(w, h), src)
		body.Close()
		closeErr := w.Close()
		if copyErr != nil {
			f.Files.Remove(ctx, item.Key)
			return copyErr
		}
		if closeErr != nil {
			f.Files.Remove(ctx, item.Key)
			return closeErr
		}
		sum := hex.EncodeToString(h.Sum(nil))
		wantMD5 := dl.MD5
		if wantMD5 == "" {
			wantMD5 = remoteMD5
		}
		if wantMD5 == "" || sum == wantMD5 {
			mtime := dl.MTime
			if mtime == 0 {
				mtime = remoteMTime
			}
			if mtime != 0 {
				if err := f.Files.SetModTime(ctx, item.Key, mtime); err != nil {
					return err
				}
			}
			report.Downloaded++
			return nil
		}
		f.Files.Remove(ctx, item.Key)
	}
	return errors.New("sync: downloaded file failed md5 verification")
}

func unzipFirst(data []byte) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	if len(zr.File) == 0 {
		return nil, errors.New("sync: empty zip")
	}
	rc, err := zr.File[0].Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

func (f *FileSyncer) uploadWebDAV(ctx context.Context, lib Library, item *Object, info AttachmentInfo, localMD5 string, stat FileInfo) error {
	rem := f.remote()
	if rem == nil {
		return errors.New("sync: webdav client not configured")
	}
	f.status("uploading file " + item.Key)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	filename := info.Filename
	if filename == "" {
		filename = item.Key
	}
	entry, err := zw.Create(filename)
	if err != nil {
		return err
	}
	r, err := f.Files.Open(ctx, item.Key)
	if err != nil {
		return err
	}
	if _, err := io.Copy(entry, r); err != nil {
		r.Close()
		return err
	}
	r.Close()
	if err := zw.Close(); err != nil {
		return err
	}
	if err := rem.Put(ctx, item.Key+".zip", bytes.NewReader(buf.Bytes()), "application/zip"); err != nil {
		return err
	}
	mtime := stat.ModTime
	if mtime == 0 {
		mtime = f.now().UnixMilli()
	}
	if err := rem.PutProperties(ctx, item.Key, mtime, localMD5); err != nil {
		return err
	}
	return f.applyFileMetadata(ctx, lib, item, localMD5, mtime, 0)
}

func (f *FileSyncer) downloadWebDAV(ctx context.Context, item *Object, remoteMD5 string, remoteMTime int64) error {
	rem := f.remote()
	if rem == nil {
		return errors.New("sync: webdav client not configured")
	}
	f.status("downloading file " + item.Key)
	r, err := rem.Get(ctx, item.Key+".zip")
	if err != nil {
		return err
	}
	defer r.Close()
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	if len(zr.File) == 0 {
		return errors.New("sync: empty webdav zip")
	}
	rc, err := zr.File[0].Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	w, err := f.Files.Create(ctx, item.Key)
	if err != nil {
		return err
	}
	if _, err := io.Copy(w, rc); err != nil {
		w.Close()
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	if remoteMTime != 0 {
		return f.Files.SetModTime(ctx, item.Key, remoteMTime)
	}
	return nil
}

const defaultWebDAVUserAgent = "Gotero/1.0 (WebDAV)"

var defaultWebDAVHTTPClient = newDefaultWebDAVHTTPClient()

func webdavSameOrigin(a, b *url.URL) bool {
	if strings.EqualFold(a.Host, b.Host) {
		return true
	}
	if !strings.EqualFold(a.Hostname(), b.Hostname()) {
		return false
	}
	defaultPort := func(u *url.URL) string {
		if p := u.Port(); p != "" {
			return p
		}
		if strings.EqualFold(u.Scheme, "https") {
			return "443"
		}
		return "80"
	}
	// Allow http(:80) -> https(:443) upgrade on the same hostname.
	if strings.EqualFold(b.Scheme, "http") && strings.EqualFold(a.Scheme, "https") &&
		defaultPort(b) == "80" && defaultPort(a) == "443" {
		return true
	}
	return defaultPort(a) == defaultPort(b)
}

func webdavCheckRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("sync: webdav stopped after 10 redirects")
	}
	prev := via[len(via)-1]
	// Never downgrade credentials over HTTPS -> HTTP, and never forward Basic Auth
	// to unrelated hosts/ports (e.g. AList/OpenList 302 redirects to pre-signed OSS/S3 CDNs).
	sameOrigin := webdavSameOrigin(req.URL, prev.URL)
	downgrade := strings.EqualFold(prev.URL.Scheme, "https") && strings.EqualFold(req.URL.Scheme, "http")
	if sameOrigin && !downgrade {
		if auth := prev.Header.Get("Authorization"); auth != "" && req.Header.Get("Authorization") == "" {
			req.Header.Set("Authorization", auth)
		}
		if depth := prev.Header.Get("Depth"); depth != "" && req.Header.Get("Depth") == "" {
			req.Header.Set("Depth", depth)
		}
	} else {
		req.Header.Del("Authorization")
	}
	if ua := prev.Header.Get("User-Agent"); ua != "" && req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", ua)
	}
	return nil
}

type WebDAVClient struct {
	RootURL              string
	Username             string
	Password             string
	UserAgent            string
	DisableDepthInfinity bool
	HTTP                 *http.Client
	MaxRetries           int
	RetryBase            time.Duration
	RetryMax             time.Duration
	Sleep                func(ctx context.Context, d time.Duration) error
	OnBackoff            func(d time.Duration)

	depthNoInfinity *atomic.Bool
	digest          *webdavDigestState
}

func (w *WebDAVClient) skipDepthInfinity() bool {
	return w.DisableDepthInfinity || (w.depthNoInfinity != nil && w.depthNoInfinity.Load())
}

func (w *WebDAVClient) markNoDepthInfinity() {
	if w.depthNoInfinity != nil {
		w.depthNoInfinity.Store(true)
	}
}

func (w *WebDAVClient) userAgent() string {
	if strings.TrimSpace(w.UserAgent) != "" {
		return w.UserAgent
	}
	return defaultWebDAVUserAgent
}

// DAVResource represents a single resource returned by WebDAV PROPFIND.
type DAVResource struct {
	Path         string
	Href         string
	IsDir        bool
	ETag         string
	LastModified string
	Size         int64
}

func (w *WebDAVClient) root() string {
	u := w.RootURL
	if u == "" {
		return ""
	}
	if !strings.HasSuffix(u, "/") {
		u += "/"
	}
	return u
}

func (w *WebDAVClient) resolveURL(relPath string) (string, error) {
	base := w.root()
	if base == "" {
		return "", errors.New("sync: webdav url not configured")
	}
	u, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	rel := strings.TrimPrefix(relPath, "/")
	if rel == "" {
		return u.String(), nil
	}
	trailingSlash := strings.HasSuffix(rel, "/")
	parts := strings.Split(strings.TrimSuffix(rel, "/"), "/")
	escaped := make([]string, 0, len(parts))
	for _, seg := range parts {
		if seg == "" || seg == "." {
			continue
		}
		escaped = append(escaped, url.PathEscape(seg))
	}
	joined := strings.Join(escaped, "/")
	if trailingSlash && joined != "" {
		joined += "/"
	}
	baseEsc := u.EscapedPath()
	if !strings.HasSuffix(baseEsc, "/") {
		baseEsc += "/"
	}
	u.RawPath = baseEsc + joined
	if unesc, uerr := url.PathUnescape(u.RawPath); uerr == nil {
		u.Path = unesc
	} else {
		u.Path = u.RawPath
	}
	return u.String(), nil
}

// Sub returns a shallow copy of WebDAVClient scoped to subPath under RootURL.
func (w *WebDAVClient) Sub(subPath string) *WebDAVClient {
	cp := *w
	clean := strings.Trim(subPath, "/")
	if clean == "" {
		cp.RootURL = w.root()
		return &cp
	}
	if resolved, err := w.resolveURL(clean + "/"); err == nil {
		cp.RootURL = resolved
		return &cp
	}
	cp.RootURL = w.root() + clean + "/"
	return &cp
}

func (w *WebDAVClient) client() *http.Client {
	if w.HTTP != nil {
		return w.HTTP
	}
	return defaultWebDAVHTTPClient
}

func (w *WebDAVClient) maxRetries() int {
	if w.MaxRetries < 0 {
		return 0
	}
	if w.MaxRetries == 0 {
		return 5
	}
	return w.MaxRetries
}

func (w *WebDAVClient) retryDelay(attempt int) time.Duration {
	base := w.RetryBase
	if base <= 0 {
		base = 200 * time.Millisecond
	}
	maxDelay := w.RetryMax
	if maxDelay <= 0 {
		maxDelay = 30 * time.Second
	}
	d := base << uint(attempt)
	if d > maxDelay || d <= 0 {
		d = maxDelay
	}
	return d
}

func (w *WebDAVClient) sleep(ctx context.Context, d time.Duration) error {
	if w.OnBackoff != nil {
		w.OnBackoff(d)
	}
	if w.Sleep != nil {
		return w.Sleep(ctx, d)
	}
	return sleepCtx(ctx, d)
}

func parseWebDAVRetryAfter(v string, now time.Time) (time.Duration, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, false
	}
	if secs, err := strconv.Atoi(v); err == nil && secs >= 0 {
		return time.Duration(secs) * time.Second, true
	}
	if t, err := http.ParseTime(v); err == nil {
		d := t.Sub(now)
		if d < 0 {
			d = 0
		}
		return d, true
	}
	return 0, false
}

func (w *WebDAVClient) newRequest(ctx context.Context, method, uri string, body io.Reader) (*http.Request, error) {
	if w.root() == "" {
		return nil, errors.New("sync: webdav url not configured")
	}
	req, err := http.NewRequestWithContext(ctx, method, uri, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", w.userAgent())
	if w.Username != "" || w.Password != "" {
		req.SetBasicAuth(w.Username, w.Password)
	}
	return req, nil
}

func isRetryableWebDAVStatus(code int) bool {
	switch code {
	case http.StatusTooManyRequests,
		http.StatusBadGateway,
		http.StatusServiceUnavailable,
		http.StatusGatewayTimeout:
		return true
	}
	return false
}

func (w *WebDAVClient) doWithRetry(ctx context.Context, method, uri string, body []byte, contentType string, headers map[string]string) (*http.Response, error) {
	retries := w.maxRetries()
	sendOnce := func(digestCh *webdavDigestChallenge) (*http.Response, error) {
		var bodyReader io.Reader
		if body != nil || method == http.MethodPut {
			bodyReader = bytes.NewReader(body)
		}
		req, err := w.newRequest(ctx, method, uri, bodyReader)
		if err != nil {
			return nil, err
		}
		if body != nil || method == http.MethodPut {
			// Always send explicit Content-Length (never Transfer-Encoding: chunked)
			// because InfiniCLOUD, Yandex, pCloud, Apache, and nginx reject chunked PUTs.
			req.ContentLength = int64(len(body))
		}
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		if digestCh != nil && (w.Username != "" || w.Password != "") {
			authHeader, aerr := digestCh.authorize(req, w.Username, w.Password, w.digest.nextNC(), "")
			if aerr == nil {
				req.Header.Set("Authorization", authHeader)
			}
		}
		return w.client().Do(req)
	}

	for attempt := 0; attempt <= retries; attempt++ {
		initialCh := w.digest.current()
		resp, err := sendOnce(initialCh)
		if err == nil && resp.StatusCode == http.StatusUnauthorized && (w.Username != "" || w.Password != "") {
			if ch, ok := parseDigestChallenge(resp.Header.Values("WWW-Authenticate")); ok && (initialCh == nil || ch.stale) {
				io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
				resp.Body.Close()
				w.digest.set(ch)
				resp, err = sendOnce(ch)
			}
		}
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if attempt == retries {
				return nil, err
			}
			if serr := w.sleep(ctx, w.retryDelay(attempt)); serr != nil {
				return nil, serr
			}
			continue
		}
		if isRetryableWebDAVStatus(resp.StatusCode) {
			if attempt < retries {
				delay := w.retryDelay(attempt)
				if ra, ok := parseWebDAVRetryAfter(resp.Header.Get("Retry-After"), time.Now()); ok {
					if w.RetryMax > 0 && ra > w.RetryMax {
						ra = w.RetryMax
					}
					delay = ra
				}
				io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
				resp.Body.Close()
				if serr := w.sleep(ctx, delay); serr != nil {
					return nil, serr
				}
				continue
			}
		}
		return resp, nil
	}
	return nil, errors.New("sync: webdav retry loop exhausted")
}

func (w *WebDAVClient) dirExists(ctx context.Context, uri string) (bool, error) {
	resp, err := w.doWithRetry(ctx, "PROPFIND", uri, []byte(propfindRequestBody), "application/xml; charset=utf-8", map[string]string{
		"Depth": "0",
	})
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	switch resp.StatusCode {
	case http.StatusMultiStatus, http.StatusOK:
		return true, nil
	case http.StatusNotFound:
		return false, nil
	default:
		return false, &APIError{Status: resp.StatusCode, Method: "PROPFIND", URL: uri, Body: string(data)}
	}
}

func (w *WebDAVClient) mkcol(ctx context.Context, uri string) error {
	resp, err := w.doWithRetry(ctx, "MKCOL", uri, nil, "", nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	switch resp.StatusCode {
	case 200, 201, 204, 301, 405:
		return nil
	case 302, 307, 308, 403, 409:
		// InfiniCLOUD, Jianguoyun, Nextcloud, Koofr, Yandex, and Synology often
		// return 403/409/302 on MKCOL against an already-existing mount root
		// (e.g. /dav/ or /). Confirm existence via PROPFIND Depth: 0 before failing.
		if exists, derr := w.dirExists(ctx, uri); derr == nil && exists {
			return nil
		}
	}
	return &APIError{Status: resp.StatusCode, Method: "MKCOL", URL: uri, Body: string(data)}
}

func (w *WebDAVClient) EnsureRoot(ctx context.Context) error {
	rootURI, err := w.resolveURL("")
	if err != nil {
		return err
	}
	err = w.mkcol(ctx, rootURI)
	if err == nil {
		return nil
	}
	if !IsStatus(err, http.StatusConflict) {
		return err
	}
	// HTTP 409 on MKCOL indicates an intermediate parent directory in RootURL
	// does not exist yet (e.g. /dav/Academic/Gotero/). Walk upward until we
	// find an existing ancestor collection, then MKCOL each missing level.
	parsed, perr := url.Parse(rootURI)
	if perr != nil {
		return err
	}
	trimmed := strings.Trim(parsed.Path, "/")
	if trimmed == "" {
		return err
	}
	segs := strings.Split(trimmed, "/")
	buildAncestor := func(n int) string {
		cp := *parsed
		if n == 0 {
			cp.Path = "/"
			cp.RawPath = "/"
			return cp.String()
		}
		esc := make([]string, n)
		for i := 0; i < n; i++ {
			esc[i] = url.PathEscape(segs[i])
		}
		cp.RawPath = "/" + strings.Join(esc, "/") + "/"
		cp.Path = "/" + strings.Join(segs[:n], "/") + "/"
		return cp.String()
	}

	existingIdx := -1
	for i := len(segs) - 1; i >= 0; i-- {
		exists, derr := w.dirExists(ctx, buildAncestor(i))
		if derr != nil {
			if IsStatus(derr, http.StatusUnauthorized) {
				return derr
			}
			continue
		}
		if exists {
			existingIdx = i
			break
		}
	}
	if existingIdx < 0 {
		return err
	}
	for j := existingIdx + 1; j <= len(segs); j++ {
		if merr := w.mkcol(ctx, buildAncestor(j)); merr != nil {
			return merr
		}
	}
	return nil
}

// EnsureDir ensures relPath (and each intermediate parent directory under RootURL) exists.
func (w *WebDAVClient) EnsureDir(ctx context.Context, relPath string) error {
	if err := w.EnsureRoot(ctx); err != nil {
		return err
	}
	clean := strings.Trim(relPath, "/")
	if clean == "" {
		return nil
	}
	parts := strings.Split(clean, "/")
	var built []string
	for _, seg := range parts {
		if seg == "" || seg == "." {
			continue
		}
		built = append(built, seg)
		uri, err := w.resolveURL(strings.Join(built, "/") + "/")
		if err != nil {
			return err
		}
		if err := w.mkcol(ctx, uri); err != nil {
			return err
		}
	}
	return nil
}

func (w *WebDAVClient) Put(ctx context.Context, name string, body io.Reader, contentType string) error {
	var data []byte
	if body != nil {
		var err error
		data, err = io.ReadAll(body)
		if err != nil {
			return err
		}
	}
	return w.PutBytes(ctx, name, data, contentType)
}

func (w *WebDAVClient) PutBytes(ctx context.Context, name string, data []byte, contentType string) error {
	uri, err := w.resolveURL(name)
	if err != nil {
		return err
	}
	resp, err := w.doWithRetry(ctx, http.MethodPut, uri, data, contentType, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != 200 && resp.StatusCode != 201 && resp.StatusCode != 204 {
		return &APIError{Status: resp.StatusCode, Method: http.MethodPut, URL: uri, Body: string(respBody)}
	}
	return nil
}

func (w *WebDAVClient) Get(ctx context.Context, name string) (io.ReadCloser, error) {
	uri, err := w.resolveURL(name)
	if err != nil {
		return nil, err
	}
	resp, err := w.doWithRetry(ctx, http.MethodGet, uri, nil, "", nil)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		return nil, &APIError{Status: resp.StatusCode, Method: http.MethodGet, URL: uri, Body: string(data)}
	}
	return resp.Body, nil
}

func (w *WebDAVClient) GetBytes(ctx context.Context, name string) ([]byte, error) {
	r, err := w.Get(ctx, name)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(r)
}

func (w *WebDAVClient) Delete(ctx context.Context, name string) error {
	uri, err := w.resolveURL(name)
	if err != nil {
		return err
	}
	resp, err := w.doWithRetry(ctx, http.MethodDelete, uri, nil, "", nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != 200 && resp.StatusCode != 204 && resp.StatusCode != 404 {
		return &APIError{Status: resp.StatusCode, Method: http.MethodDelete, URL: uri, Body: string(data)}
	}
	return nil
}

const propfindRequestBody = `<?xml version="1.0" encoding="utf-8"?>` +
	`<D:propfind xmlns:D="DAV:"><D:prop><D:resourcetype/><D:getetag/><D:getlastmodified/><D:getcontentlength/></D:prop></D:propfind>`

type propfindMultistatus struct {
	Responses []propfindResponse `xml:"response"`
}

type propfindResponse struct {
	Href      string             `xml:"href"`
	Propstats []propfindPropstat `xml:"propstat"`
}

type propfindPropstat struct {
	Status string       `xml:"status"`
	Prop   propfindProp `xml:"prop"`
}

type propfindProp struct {
	ResourceType  propfindResourceType `xml:"resourcetype"`
	ETag          string               `xml:"getetag"`
	LastModified  string               `xml:"getlastmodified"`
	ContentLength string               `xml:"getcontentlength"`
}

type propfindResourceType struct {
	Collection *struct{} `xml:"collection"`
}

// Propfind queries WebDAV directory/resource metadata using Depth ("0", "1", or "infinity").
func (w *WebDAVClient) Propfind(ctx context.Context, relPath, depth string) ([]DAVResource, error) {
	if depth == "" {
		depth = "1"
	}
	uri, err := w.resolveURL(relPath)
	if err != nil {
		return nil, err
	}
	resp, err := w.doWithRetry(ctx, "PROPFIND", uri, []byte(propfindRequestBody), "application/xml; charset=utf-8", map[string]string{
		"Depth": depth,
	})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16*1024*1024))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 207 && resp.StatusCode != 200 {
		return nil, &APIError{Status: resp.StatusCode, Method: "PROPFIND", URL: uri, Body: string(data)}
	}
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	var ms propfindMultistatus
	if err := xml.Unmarshal(data, &ms); err != nil {
		return nil, fmt.Errorf("sync: decode propfind xml: %w", err)
	}
	basePath := ""
	if parsedRoot, perr := url.Parse(w.root()); perr == nil {
		basePath = parsedRoot.Path
	}
	resources := make([]DAVResource, 0, len(ms.Responses))
	for _, r := range ms.Responses {
		trimmedHref := strings.TrimSpace(r.Href)
		res := DAVResource{
			Href: trimmedHref,
			Path: normalizeDAVHref(trimmedHref, basePath),
		}
		for _, ps := range r.Propstats {
			if ps.Status != "" && !strings.Contains(ps.Status, "200") {
				continue
			}
			if ps.Prop.ResourceType.Collection != nil {
				res.IsDir = true
			}
			if etag := strings.TrimSpace(ps.Prop.ETag); etag != "" {
				res.ETag = etag
			}
			if lm := strings.TrimSpace(ps.Prop.LastModified); lm != "" {
				res.LastModified = lm
			}
			if cl := strings.TrimSpace(ps.Prop.ContentLength); cl != "" {
				if n, nerr := strconv.ParseInt(cl, 10, 64); nerr == nil {
					res.Size = n
				}
			}
		}
		if res.IsDir || strings.HasSuffix(trimmedHref, "/") {
			res.IsDir = true
		}
		resources = append(resources, res)
	}
	return resources, nil
}

func normalizeDAVHref(href, basePath string) string {
	href = strings.TrimSpace(href)
	p := href
	if u, err := url.Parse(href); err == nil && u.Path != "" {
		p = u.Path
	} else if unesc, err := url.PathUnescape(href); err == nil {
		p = unesc
	}
	cleanP := path.Clean("/" + p)
	cleanBase := path.Clean("/" + basePath)
	if cleanBase != "/" {
		if cleanP == cleanBase {
			return ""
		}
		if strings.HasPrefix(cleanP, cleanBase+"/") {
			cleanP = strings.TrimPrefix(cleanP, cleanBase+"/")
		}
	}
	return strings.TrimPrefix(cleanP, "/")
}

type webdavProperties struct {
	Version string `xml:"version,attr"`
	MTime   string `xml:"mtime"`
	Hash    string `xml:"hash"`
}

func (w *WebDAVClient) PutProperties(ctx context.Context, key string, mtime int64, hash string) error {
	body := "<properties version=\"1\"><mtime>" + strconv.FormatInt(mtime, 10) + "</mtime><hash>" + hash + "</hash></properties>"
	return w.Put(ctx, key+".prop", strings.NewReader(body), "text/xml")
}

func (w *WebDAVClient) Properties(ctx context.Context, key string) (int64, string, bool, error) {
	r, err := w.Get(ctx, key+".prop")
	if err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) && apiErr.Status == 404 {
			return 0, "", false, nil
		}
		return 0, "", false, err
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, 64*1024))
	if err != nil {
		return 0, "", false, err
	}
	var props webdavProperties
	if err := xml.Unmarshal(data, &props); err != nil {
		return 0, "", false, err
	}
	mtime, _ := strconv.ParseInt(strings.TrimSpace(props.MTime), 10, 64)
	return mtime, strings.TrimSpace(props.Hash), true, nil
}
