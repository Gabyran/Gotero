package sync

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type mockRule struct {
	Method     string
	PathPart   string
	Status     int
	RetryAfter int
	Backoff    int
	Drop       bool
	Times      int
	matched    int
}

type mockObject struct {
	key     string
	version int
	data    map[string]any
}

type mockSetting struct {
	value   any
	version int
}

type mockDeletion struct {
	typ     ObjectType
	key     string
	version int
}

type mockFile struct {
	data     []byte
	md5      string
	mtime    int64
	filename string
}

type mockUpload struct {
	lib     string
	itemKey string
	md5     string
	mtime   int64
	name    string
	data    []byte
	done    bool
}

type mockFullText struct {
	content string
	version int
}

type mockLibrary struct {
	version         int
	objects         map[ObjectType]map[string]*mockObject
	settings        map[string]mockSetting
	deleted         []mockDeletion
	deleteLogStart  int
	files           map[string]*mockFile
	fulltext        map[string]*mockFullText
	fulltextVersion int
}

type mockAPI struct {
	t               *testing.T
	mu              sync.Mutex
	srv             *httptest.Server
	userID          int64
	apiKey          string
	libs            map[string]*mockLibrary
	tokens          map[string]bool
	uploads         map[string]*mockUpload
	rules           []*mockRule
	requests        int64
	maxBatch        int
	readOnly        bool
	quota           int64
	backoffOnce     int
	fileMD5Override map[string]string
	fileCompressed  map[string]bool
	paths           map[string]int
	schemaVersion   int
}

func newMockAPI(t *testing.T) *mockAPI {
	t.Helper()
	m := &mockAPI{
		t:             t,
		userID:        12345,
		apiKey:        "test-api-key",
		libs:          make(map[string]*mockLibrary),
		tokens:        make(map[string]bool),
		uploads:       make(map[string]*mockUpload),
		paths:         make(map[string]int),
		schemaVersion: 40,
	}
	m.srv = httptest.NewServer(http.HandlerFunc(m.handle))
	t.Cleanup(m.srv.Close)
	return m
}

func (m *mockAPI) client() *Client {
	c := NewClient(m.apiKey)
	c.BaseURL = m.srv.URL + "/"
	c.Sleep = func(ctx context.Context, d time.Duration) error { return nil }
	c.MaxRetries = 5
	c.RetryBase = time.Millisecond
	return c
}

func (m *mockAPI) lib(lib Library) *mockLibrary {
	key := lib.String()
	l, ok := m.libs[key]
	if !ok {
		l = &mockLibrary{
			objects:  make(map[ObjectType]map[string]*mockObject),
			settings: make(map[string]mockSetting),
			files:    make(map[string]*mockFile),
			fulltext: make(map[string]*mockFullText),
		}
		for _, typ := range []ObjectType{TypeItem, TypeCollection, TypeSearch} {
			l.objects[typ] = make(map[string]*mockObject)
		}
		m.libs[key] = l
	}
	return l
}

func (m *mockAPI) version(lib Library) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lib(lib).version
}

func (m *mockAPI) addObject(lib Library, typ ObjectType, key string, data map[string]any) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	l := m.lib(lib)
	if l.objects[typ] == nil {
		l.objects[typ] = make(map[string]*mockObject)
	}
	l.version++
	stored := cloneMap(data)
	stored["key"] = key
	stored["version"] = l.version
	l.objects[typ][key] = &mockObject{key: key, version: l.version, data: stored}
	return l.version
}

func (m *mockAPI) editObject(lib Library, typ ObjectType, key string, patch map[string]any) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	l := m.lib(lib)
	obj := l.objects[typ][key]
	if obj == nil {
		m.t.Fatalf("mock: object %s/%s not found", typ, key)
	}
	for k, v := range patch {
		obj.data[k] = v
	}
	l.version++
	obj.version = l.version
	obj.data["version"] = l.version
	return l.version
}

func (m *mockAPI) deleteObject(lib Library, typ ObjectType, key string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	l := m.lib(lib)
	delete(l.objects[typ], key)
	l.version++
	l.deleted = append(l.deleted, mockDeletion{typ: typ, key: key, version: l.version})
	return l.version
}

func (m *mockAPI) setFullText(lib Library, key, content string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	l := m.lib(lib)
	l.version++
	l.fulltext[key] = &mockFullText{content: content, version: l.version}
	return l.version
}

func (m *mockAPI) addFile(lib Library, key string, data []byte, mtime int64, filename string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	sum := md5.Sum(data)
	m.lib(lib).files[key] = &mockFile{data: append([]byte(nil), data...), md5: hex.EncodeToString(sum[:]), mtime: mtime, filename: filename}
}

func (m *mockAPI) getFile(lib Library, key string) *mockFile {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lib(lib).files[key]
}

func (m *mockAPI) addRule(r mockRule) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r.Times == 0 {
		r.Times = 1
	}
	rr := r
	m.rules = append(m.rules, &rr)
}

func (m *mockAPI) pathCount(part string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.paths[part]
}

func (m *mockAPI) handle(w http.ResponseWriter, r *http.Request) {
	atomic.AddInt64(&m.requests, 1)
	m.mu.Lock()
	m.paths[r.URL.Path]++
	rules := append([]*mockRule(nil), m.rules...)
	m.mu.Unlock()
	for _, rule := range rules {
		if rule.Times <= 0 {
			continue
		}
		if rule.Method != "" && rule.Method != r.Method {
			continue
		}
		if rule.PathPart != "" && !strings.Contains(r.URL.Path, rule.PathPart) {
			continue
		}
		m.mu.Lock()
		rule.Times--
		m.mu.Unlock()
		if rule.Drop {
			hj, ok := w.(http.Hijacker)
			if !ok {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			conn, _, err := hj.Hijack()
			if err == nil {
				conn.Close()
			}
			return
		}
		if rule.Backoff > 0 {
			w.Header().Set("Backoff", strconv.Itoa(rule.Backoff))
		}
		if rule.RetryAfter > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(rule.RetryAfter))
		}
		status := rule.Status
		if status == 0 {
			status = http.StatusServiceUnavailable
		}
		w.WriteHeader(status)
		return
	}

	if m.backoffOnce > 0 {
		m.mu.Lock()
		n := m.backoffOnce
		m.backoffOnce = 0
		m.mu.Unlock()
		w.Header().Set("Backoff", strconv.Itoa(n))
	}

	if r.URL.Path == "/upload" || strings.HasPrefix(r.URL.Path, "/upload/") {
		m.handleUpload(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/download/") {
		m.handleDownload(w, r)
		return
	}
	if r.Header.Get("Zotero-API-Key") != m.apiKey {
		w.WriteHeader(http.StatusForbidden)
		io.WriteString(w, "invalid key")
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/")
	switch path {
	case "keys/current":
		m.handleKeys(w, r)
		return
	}
	parts := strings.Split(path, "/")
	if len(parts) < 3 {
		http.NotFound(w, r)
		return
	}
	var lib Library
	switch parts[0] {
	case "users":
		id, _ := strconv.ParseInt(parts[1], 10, 64)
		lib = Library{Type: UserLibrary, ID: id}
	case "groups":
		id, _ := strconv.ParseInt(parts[1], 10, 64)
		lib = Library{Type: GroupLibrary, ID: id}
	default:
		http.NotFound(w, r)
		return
	}
	rest := strings.Join(parts[2:], "/")
	m.handleLibrary(w, r, lib, rest)
}

func (m *mockAPI) handleKeys(w http.ResponseWriter, r *http.Request) {
	access := map[string]any{
		"user": map[string]any{"library": true, "files": true, "notes": true, "write": !m.readOnly},
		"groups": map[string]any{
			"all": map[string]any{"library": true, "write": !m.readOnly},
		},
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"userID":   m.userID,
		"username": "Test User",
		"access":   access,
	})
}

func (m *mockAPI) lmw(w http.ResponseWriter, lib Library) {
	w.Header().Set("Last-Modified-Version", strconv.Itoa(m.version(lib)))
}

func (m *mockAPI) handleLibrary(w http.ResponseWriter, r *http.Request, lib Library, rest string) {
	switch {
	case rest == "groups":
		v, _ := strconv.Atoi(r.URL.Query().Get("format"))
		_ = v
		w.Header().Set("Last-Modified-Version", "1")
		writeJSON(w, http.StatusOK, map[string]int{})
		return
	case rest == "settings":
		m.handleSettings(w, r, lib)
		return
	case rest == "deleted":
		m.handleDeleted(w, r, lib)
		return
	case rest == "fulltext":
		m.handleFullTextCollection(w, r, lib)
		return
	case rest == "items/top":
		m.handleObjects(w, r, lib, TypeItem, true)
		return
	case rest == "items":
		m.handleObjects(w, r, lib, TypeItem, false)
		return
	case rest == "collections":
		m.handleObjects(w, r, lib, TypeCollection, false)
		return
	case rest == "searches":
		m.handleObjects(w, r, lib, TypeSearch, false)
		return
	}
	if strings.HasPrefix(rest, "items/") {
		tail := strings.TrimPrefix(rest, "items/")
		if strings.HasSuffix(tail, "/file") {
			m.handleFile(w, r, lib, strings.TrimSuffix(tail, "/file"))
			return
		}
		if strings.HasSuffix(tail, "/fulltext") {
			m.handleItemFullText(w, r, lib, strings.TrimSuffix(tail, "/fulltext"))
			return
		}
		m.handleSingleObject(w, r, lib, TypeItem, tail)
		return
	}
	http.NotFound(w, r)
}

func (m *mockAPI) handleObjects(w http.ResponseWriter, r *http.Request, lib Library, typ ObjectType, top bool) {
	m.mu.Lock()
	l := m.lib(lib)
	version := l.version
	m.mu.Unlock()

	if sinceHeader := r.Header.Get("If-Modified-Since-Version"); sinceHeader != "" {
		if since, _ := strconv.Atoi(sinceHeader); since >= version {
			m.lmw(w, lib)
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	if r.Method == http.MethodDelete {
		m.handleDeleteObjects(w, r, lib, typ)
		return
	}
	if r.Method == http.MethodPost {
		m.handleWriteObjects(w, r, lib, typ)
		return
	}

	since, _ := strconv.Atoi(r.URL.Query().Get("since"))
	includeTrashed := r.URL.Query().Get("includeTrashed") == "1"
	format := r.URL.Query().Get("format")

	filterKeys := map[string]bool{}
	if raw := r.URL.Query().Get(typ.KeyParam()); raw != "" {
		for _, k := range strings.Split(raw, ",") {
			filterKeys[k] = true
		}
	}

	m.mu.Lock()
	type entry struct {
		key     string
		version int
		data    map[string]any
	}
	var entries []entry
	scan := func(key string, obj *mockObject) {
		if typ == TypeItem {
			if !includeTrashed && boolField(obj.data, "deleted") {
				return
			}
			if top && stringField(obj.data, "parentItem") != "" {
				return
			}
		}
		if format == "versions" && since > 0 && obj.version <= since {
			return
		}
		if format != "versions" && obj.version <= since {
			return
		}
		entries = append(entries, entry{key: key, version: obj.version, data: obj.data})
	}
	if len(filterKeys) > 0 {
		for key := range filterKeys {
			if obj := l.objects[typ][key]; obj != nil {
				scan(key, obj)
			}
		}
	} else {
		for key, obj := range l.objects[typ] {
			scan(key, obj)
		}
	}
	m.mu.Unlock()
	sort.Slice(entries, func(i, j int) bool { return entries[i].key < entries[j].key })

	if format == "versions" {
		out := make(map[string]int, len(entries))
		for _, e := range entries {
			out[e.key] = e.version
		}
		m.lmw(w, lib)
		writeJSON(w, http.StatusOK, out)
		return
	}

	start, _ := strconv.Atoi(r.URL.Query().Get("start"))
	limit := 100
	if v := r.URL.Query().Get("limit"); v != "" {
		limit, _ = strconv.Atoi(v)
	}
	if start > len(entries) {
		start = len(entries)
	}
	end := start + limit
	if end > len(entries) {
		end = len(entries)
	}
	out := make([]map[string]any, 0, end-start)
	for _, e := range entries[start:end] {
		out = append(out, wrapObject(lib, typ, e.key, e.version, e.data))
	}
	w.Header().Set("Total-Results", strconv.Itoa(len(entries)))
	m.lmw(w, lib)
	if end < len(entries) {
		next := *r.URL
		q := next.Query()
		q.Set("start", strconv.Itoa(end))
		next.RawQuery = q.Encode()
		w.Header().Set("Link", fmt.Sprintf("<%s%s>; rel=\"next\"", m.srv.URL, next.String()))
	}
	writeJSON(w, http.StatusOK, out)
}

func (m *mockAPI) handleSingleObject(w http.ResponseWriter, r *http.Request, lib Library, typ ObjectType, key string) {
	m.mu.Lock()
	obj := m.lib(lib).objects[typ][key]
	version := m.lib(lib).version
	m.mu.Unlock()
	if obj == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Last-Modified-Version", strconv.Itoa(version))
	writeJSON(w, http.StatusOK, wrapObject(lib, typ, key, obj.version, obj.data))
}

func (m *mockAPI) handleWriteObjects(w http.ResponseWriter, r *http.Request, lib Library, typ ObjectType) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	var incoming []map[string]any
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.UseNumber()
	if err := dec.Decode(&incoming); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, "invalid json")
		return
	}
	m.mu.Lock()
	if len(incoming) > m.maxBatch {
		m.maxBatch = len(incoming)
	}
	m.mu.Unlock()
	if len(incoming) > 50 {
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, "too many objects")
		return
	}
	versionHeader := r.Header.Get("If-Unmodified-Since-Version")
	token := r.Header.Get("Zotero-Write-Token")
	if versionHeader == "" && token == "" {
		w.WriteHeader(http.StatusPreconditionRequired)
		io.WriteString(w, "If-Unmodified-Since-Version or Zotero-Write-Token required")
		return
	}
	m.mu.Lock()
	l := m.lib(lib)
	if versionHeader != "" {
		if v, _ := strconv.Atoi(versionHeader); v != l.version {
			m.mu.Unlock()
			m.lmw(w, lib)
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
	}
	if token != "" {
		if m.tokens[token] {
			m.mu.Unlock()
			m.lmw(w, lib)
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		m.tokens[token] = true
	}
	type success struct {
		key  string
		ver  int
		data map[string]any
	}
	var successes []success
	var unchanged []string
	var failures []map[string]any
	for _, obj := range incoming {
		key := stringField(obj, "key")
		if key == "" {
			key = fmt.Sprintf("GEN%05d", l.version+len(successes)+1)
			obj["key"] = key
		}
		requested := intField(obj, "version")
		existing := l.objects[typ][key]
		if existing != nil {
			if requested != int64(existing.version) {
				failures = append(failures, map[string]any{
					"key": key, "code": 412, "message": "precondition failed",
					"data": map[string]any{"key": key, "version": existing.version},
				})
				continue
			}
			same := true
			for k, v := range obj {
				if k == "version" || k == "key" {
					continue
				}
				if !reflect.DeepEqual(existing.data[k], v) {
					same = false
					break
				}
			}
			if same {
				unchanged = append(unchanged, key)
				continue
			}
			l.version++
			stored := cloneMap(obj)
			stored["key"] = key
			stored["version"] = l.version
			existing.data = stored
			existing.version = l.version
			successes = append(successes, success{key: key, ver: l.version, data: stored})
			continue
		}
		if requested != 0 {
			failures = append(failures, map[string]any{
				"key": key, "code": 412, "message": "object does not exist",
			})
			continue
		}
		l.version++
		stored := cloneMap(obj)
		stored["key"] = key
		stored["version"] = l.version
		l.objects[typ][key] = &mockObject{key: key, version: l.version, data: stored}
		successes = append(successes, success{key: key, ver: l.version, data: stored})
	}
	libVersion := l.version
	m.mu.Unlock()

	out := map[string]any{
		"successful": []map[string]any{},
		"unchanged":  unchanged,
		"failed":     failures,
	}
	succ := out["successful"].([]map[string]any)
	for _, s := range successes {
		succ = append(succ, wrapObject(lib, typ, s.key, s.ver, s.data))
	}
	out["successful"] = succ
	w.Header().Set("Last-Modified-Version", strconv.Itoa(libVersion))
	writeJSON(w, http.StatusOK, out)
}

func (m *mockAPI) handleDeleteObjects(w http.ResponseWriter, r *http.Request, lib Library, typ ObjectType) {
	versionHeader := r.Header.Get("If-Unmodified-Since-Version")
	if versionHeader == "" {
		w.WriteHeader(http.StatusPreconditionRequired)
		return
	}
	m.mu.Lock()
	l := m.lib(lib)
	if v, _ := strconv.Atoi(versionHeader); v != l.version {
		m.mu.Unlock()
		m.lmw(w, lib)
		w.WriteHeader(http.StatusPreconditionFailed)
		return
	}
	raw := r.URL.Query().Get(typ.KeyParam())
	for _, key := range strings.Split(raw, ",") {
		if key == "" {
			continue
		}
		if _, ok := l.objects[typ][key]; !ok {
			continue
		}
		delete(l.objects[typ], key)
		l.version++
		l.deleted = append(l.deleted, mockDeletion{typ: typ, key: key, version: l.version})
	}
	version := l.version
	m.mu.Unlock()
	w.Header().Set("Last-Modified-Version", strconv.Itoa(version))
	w.WriteHeader(http.StatusNoContent)
}

func (m *mockAPI) handleDeleted(w http.ResponseWriter, r *http.Request, lib Library) {
	since, _ := strconv.Atoi(r.URL.Query().Get("since"))
	m.mu.Lock()
	l := m.lib(lib)
	if since < l.deleteLogStart {
		m.mu.Unlock()
		w.WriteHeader(http.StatusConflict)
		io.WriteString(w, "since is earlier than the beginning of the delete log")
		return
	}
	out := map[string][]string{"collections": {}, "searches": {}, "items": {}, "tags": {}}
	for _, d := range l.deleted {
		if d.version <= since {
			continue
		}
		key := string(d.typ.Plural())
		out[key] = append(out[key], d.key)
	}
	version := l.version
	m.mu.Unlock()
	w.Header().Set("Last-Modified-Version", strconv.Itoa(version))
	writeJSON(w, http.StatusOK, out)
}

func (m *mockAPI) handleSettings(w http.ResponseWriter, r *http.Request, lib Library) {
	switch r.Method {
	case http.MethodGet:
		m.mu.Lock()
		l := m.lib(lib)
		if h := r.Header.Get("If-Modified-Since-Version"); h != "" {
			if v, _ := strconv.Atoi(h); v == l.version {
				m.mu.Unlock()
				m.lmw(w, lib)
				w.WriteHeader(http.StatusNotModified)
				return
			}
		}
		since, _ := strconv.Atoi(r.URL.Query().Get("since"))
		out := map[string]any{}
		for key, s := range l.settings {
			if s.version > since {
				out[key] = map[string]any{"value": s.value, "version": s.version}
			}
		}
		version := l.version
		m.mu.Unlock()
		w.Header().Set("Last-Modified-Version", strconv.Itoa(version))
		writeJSON(w, http.StatusOK, out)
	case http.MethodPost:
		body, _ := io.ReadAll(r.Body)
		var incoming map[string]struct {
			Value any `json:"value"`
		}
		dec := json.NewDecoder(strings.NewReader(string(body)))
		dec.UseNumber()
		if err := dec.Decode(&incoming); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		l := m.lib(lib)
		if h := r.Header.Get("If-Unmodified-Since-Version"); h != "" {
			if v, _ := strconv.Atoi(h); v != l.version {
				m.mu.Unlock()
				w.WriteHeader(http.StatusPreconditionFailed)
				return
			}
		} else {
			m.mu.Unlock()
			w.WriteHeader(http.StatusPreconditionRequired)
			return
		}
		for key, s := range incoming {
			l.version++
			l.settings[key] = mockSetting{value: s.Value, version: l.version}
		}
		version := l.version
		m.mu.Unlock()
		w.Header().Set("Last-Modified-Version", strconv.Itoa(version))
		w.WriteHeader(http.StatusNoContent)
	case http.MethodDelete:
		m.mu.Lock()
		l := m.lib(lib)
		if h := r.Header.Get("If-Unmodified-Since-Version"); h != "" {
			if v, _ := strconv.Atoi(h); v != l.version {
				m.mu.Unlock()
				w.WriteHeader(http.StatusPreconditionFailed)
				return
			}
		} else {
			m.mu.Unlock()
			w.WriteHeader(http.StatusPreconditionRequired)
			return
		}
		for _, key := range strings.Split(r.URL.Query().Get("settingKey"), ",") {
			if _, ok := l.settings[key]; ok {
				delete(l.settings, key)
				l.version++
			}
		}
		version := l.version
		m.mu.Unlock()
		w.Header().Set("Last-Modified-Version", strconv.Itoa(version))
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (m *mockAPI) handleFile(w http.ResponseWriter, r *http.Request, lib Library, itemKey string) {
	switch r.Method {
	case http.MethodGet:
		m.mu.Lock()
		f := m.lib(lib).files[itemKey]
		override := ""
		if m.fileMD5Override != nil {
			override = m.fileMD5Override[itemKey]
		}
		m.mu.Unlock()
		if f == nil {
			http.NotFound(w, r)
			return
		}
		sum := f.md5
		if override != "" {
			sum = override
		}
		w.Header().Set("Zotero-File-MD5", sum)
		w.Header().Set("Zotero-File-Modification-Time", strconv.FormatInt(f.mtime, 10))
		compressed := "No"
		m.mu.Lock()
		if m.fileCompressed != nil && m.fileCompressed[itemKey] {
			compressed = "Yes"
		}
		m.mu.Unlock()
		w.Header().Set("Zotero-File-Compressed", compressed)
		w.Header().Set("Location", m.srv.URL+"/download/"+itemKey)
		w.WriteHeader(http.StatusFound)
	case http.MethodPost:
		if err := r.ParseForm(); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if r.Form.Get("upload") != "" {
			m.registerUpload(w, r, lib, itemKey)
			return
		}
		m.authorizeUpload(w, r, lib, itemKey)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (m *mockAPI) authorizeUpload(w http.ResponseWriter, r *http.Request, lib Library, itemKey string) {
	ifMatch := r.Header.Get("If-Match")
	ifNone := r.Header.Get("If-None-Match")
	if ifMatch == "" && ifNone == "" {
		w.WriteHeader(http.StatusPreconditionRequired)
		return
	}
	m.mu.Lock()
	l := m.lib(lib)
	existing := l.files[itemKey]
	if ifMatch != "" && (existing == nil || existing.md5 != ifMatch) {
		m.mu.Unlock()
		w.WriteHeader(http.StatusPreconditionFailed)
		return
	}
	if ifNone == "*" && existing != nil {
		m.mu.Unlock()
		w.WriteHeader(http.StatusPreconditionFailed)
		return
	}
	md5sum := r.Form.Get("md5")
	if existing != nil && existing.md5 == md5sum {
		version := l.version
		m.mu.Unlock()
		w.Header().Set("Last-Modified-Version", strconv.Itoa(version))
		writeJSON(w, http.StatusOK, map[string]any{"exists": 1})
		return
	}
	size, _ := strconv.ParseInt(r.Form.Get("filesize"), 10, 64)
	if m.quota > 0 && size > m.quota {
		m.mu.Unlock()
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		return
	}
	token := fmt.Sprintf("upload-%d", len(m.uploads)+1)
	upload := &mockUpload{
		lib:     lib.String(),
		itemKey: itemKey,
		md5:     md5sum,
		mtime:   int64(parseInt64(r.Form.Get("mtime"))),
		name:    r.Form.Get("filename"),
	}
	m.uploads[token] = upload
	version := l.version
	m.mu.Unlock()
	boundary := "----zoteroBoundary" + token
	prefix := "--" + boundary + "\r\n" +
		"Content-Disposition: form-data; name=\"uploadKey\"\r\n\r\n" + token + "\r\n" +
		"--" + boundary + "\r\n" +
		"Content-Disposition: form-data; name=\"file\"; filename=\"" + upload.name + "\"\r\n" +
		"Content-Type: application/octet-stream\r\n\r\n"
	suffix := "\r\n--" + boundary + "--\r\n"
	w.Header().Set("Last-Modified-Version", strconv.Itoa(version))
	writeJSON(w, http.StatusOK, map[string]any{
		"url":         m.srv.URL + "/upload/" + token,
		"contentType": "multipart/form-data; boundary=" + boundary,
		"prefix":      prefix,
		"suffix":      suffix,
		"uploadKey":   token,
	})
}

func (m *mockAPI) handleUpload(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimPrefix(r.URL.Path, "/upload/")
	_, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	reader := multipart.NewReader(r.Body, params["boundary"])
	form, err := reader.ReadForm(32 << 20)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, "bad multipart: "+err.Error())
		return
	}
	defer form.RemoveAll()
	files := form.File["file"]
	if len(files) == 0 {
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, "no file part")
		return
	}
	f, err := files[0].Open()
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	data, err := io.ReadAll(f)
	f.Close()
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	m.mu.Lock()
	upload := m.uploads[token]
	if upload == nil {
		m.mu.Unlock()
		http.NotFound(w, r)
		return
	}
	upload.data = data
	m.mu.Unlock()
	w.WriteHeader(http.StatusCreated)
}

func (m *mockAPI) registerUpload(w http.ResponseWriter, r *http.Request, lib Library, itemKey string) {
	token := r.Form.Get("upload")
	ifMatch := r.Header.Get("If-Match")
	ifNone := r.Header.Get("If-None-Match")
	if ifMatch == "" && ifNone == "" {
		w.WriteHeader(http.StatusPreconditionRequired)
		return
	}
	m.mu.Lock()
	l := m.lib(lib)
	upload := m.uploads[token]
	if upload == nil || upload.itemKey != itemKey {
		m.mu.Unlock()
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	existing := l.files[itemKey]
	if ifMatch != "" && (existing == nil || existing.md5 != ifMatch) {
		m.mu.Unlock()
		w.WriteHeader(http.StatusPreconditionFailed)
		return
	}
	if ifNone == "*" && existing != nil {
		m.mu.Unlock()
		w.WriteHeader(http.StatusPreconditionFailed)
		return
	}
	sum := md5.Sum(upload.data)
	actual := hex.EncodeToString(sum[:])
	if upload.md5 != "" && actual != upload.md5 {
		m.mu.Unlock()
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, "md5 mismatch")
		return
	}
	l.files[itemKey] = &mockFile{data: upload.data, md5: actual, mtime: upload.mtime, filename: upload.name}
	l.version++
	version := l.version
	if obj := l.objects[TypeItem][itemKey]; obj != nil {
		obj.data["md5"] = actual
		obj.data["mtime"] = upload.mtime
		obj.data["filename"] = upload.name
		obj.version = version
		obj.data["version"] = version
	}
	m.mu.Unlock()
	w.Header().Set("Last-Modified-Version", strconv.Itoa(version))
	w.Header().Set("Zotero-Library-Version", strconv.Itoa(version))
	w.WriteHeader(http.StatusNoContent)
}

func (m *mockAPI) handleDownload(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimPrefix(r.URL.Path, "/download/")
	m.mu.Lock()
	var f *mockFile
	for _, l := range m.libs {
		if file, ok := l.files[key]; ok {
			f = file
			break
		}
	}
	m.mu.Unlock()
	if f == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("ETag", "\""+f.md5+"\"")
	w.Write(f.data)
}

func (m *mockAPI) handleFullTextCollection(w http.ResponseWriter, r *http.Request, lib Library) {
	if r.Method == http.MethodPost {
		m.uploadFullText(w, r, lib)
		return
	}
	m.mu.Lock()
	l := m.lib(lib)
	if since, _ := strconv.Atoi(r.URL.Query().Get("since")); since > 0 {
		out := map[string]int{}
		for key, ft := range l.fulltext {
			if ft.version > since {
				out[key] = ft.version
			}
		}
		version := l.version
		m.mu.Unlock()
		w.Header().Set("Last-Modified-Version", strconv.Itoa(version))
		writeJSON(w, http.StatusOK, out)
		return
	}
	out := map[string]int{}
	for key, ft := range l.fulltext {
		out[key] = ft.version
	}
	version := l.version
	m.mu.Unlock()
	w.Header().Set("Last-Modified-Version", strconv.Itoa(version))
	writeJSON(w, http.StatusOK, out)
}

func (m *mockAPI) uploadFullText(w http.ResponseWriter, r *http.Request, lib Library) {
	body, _ := io.ReadAll(r.Body)
	var incoming []map[string]any
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.UseNumber()
	if err := dec.Decode(&incoming); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	m.mu.Lock()
	l := m.lib(lib)
	if h := r.Header.Get("If-Unmodified-Since-Version"); h != "" {
		if v, _ := strconv.Atoi(h); v != l.version {
			m.mu.Unlock()
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
	} else {
		m.mu.Unlock()
		w.WriteHeader(http.StatusPreconditionRequired)
		return
	}
	var successful []map[string]any
	for _, obj := range incoming {
		key := stringField(obj, "key")
		l.version++
		l.fulltext[key] = &mockFullText{content: stringField(obj, "content"), version: l.version}
		successful = append(successful, map[string]any{"key": key, "version": l.version})
	}
	version := l.version
	m.mu.Unlock()
	w.Header().Set("Last-Modified-Version", strconv.Itoa(version))
	writeJSON(w, http.StatusOK, map[string]any{"successful": successful, "unchanged": []string{}, "failed": []map[string]any{}})
}

func (m *mockAPI) handleItemFullText(w http.ResponseWriter, r *http.Request, lib Library, key string) {
	switch r.Method {
	case http.MethodGet:
		m.mu.Lock()
		l := m.lib(lib)
		ft := l.fulltext[key]
		m.mu.Unlock()
		if ft == nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Last-Modified-Version", strconv.Itoa(ft.version))
		writeJSON(w, http.StatusOK, map[string]any{"content": ft.content})
	case http.MethodPut:
		body, _ := io.ReadAll(r.Body)
		var payload map[string]any
		if err := json.Unmarshal(body, &payload); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		l := m.lib(lib)
		l.version++
		l.fulltext[key] = &mockFullText{content: stringField(payload, "content"), version: l.version}
		version := l.version
		m.mu.Unlock()
		w.Header().Set("Last-Modified-Version", strconv.Itoa(version))
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func wrapObject(lib Library, typ ObjectType, key string, version int, data map[string]any) map[string]any {
	return map[string]any{
		"key":     key,
		"version": version,
		"library": map[string]any{"type": string(lib.Type), "id": lib.ID, "name": "Test Library"},
		"data":    data,
	}
}

func parseInt64(s string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	return n
}
