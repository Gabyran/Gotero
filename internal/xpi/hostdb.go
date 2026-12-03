package xpi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/dop251/goja"
	"github.com/egoist/mygo/plugins/sqlite"
)

const (
	dbBusyTimeout   = 5 * time.Second
	dbTxWaitTimeout = 30 * time.Second
)

type dbResultKind int

const (
	dbRowsResult dbResultKind = iota
	dbInsertResult
	dbChangesResult
	dbTrueResult
)

type dbTx struct {
	active    bool
	began     bool
	exclusive bool
	id        string
	start     time.Time

	snapTaken bool
	snapPath  string
}

type dbHandle struct {
	p    *Plugin
	reg  *dbRegistry
	key  string
	path string

	mu   sync.Mutex
	cond *sync.Cond
	seq  uint64
	turn uint64

	db   *sqlite.DB
	lib  *sqlite.DB
	gone bool

	txmu   sync.Mutex
	txbusy bool
	txq    []chan struct{}

	tx dbTx

	active atomic.Bool
	start  atomic.Int64
	txIDv  atomic.Value

	wmu     sync.Mutex
	waiters []chan struct{}
}

type dbRegistry struct {
	p       *Plugin
	dir     string
	mu      sync.Mutex
	handles map[string]*dbHandle
	watch   sync.Once
}

var dbRegs sync.Map

func dbRegFor(p *Plugin) *dbRegistry {
	if v, ok := dbRegs.Load(p); ok {
		return v.(*dbRegistry)
	}
	r := &dbRegistry{p: p, dir: p.dataDir, handles: map[string]*dbHandle{}}
	v, _ := dbRegs.LoadOrStore(p, r)
	return v.(*dbRegistry)
}

func (r *dbRegistry) handleFor(name string) *dbHandle {
	key := dbNameKey(name)
	r.mu.Lock()
	defer r.mu.Unlock()
	if h := r.handles[key]; h != nil {
		return h
	}
	h := &dbHandle{
		p:    r.p,
		reg:  r,
		key:  key,
		path: filepath.Join(r.dir, key+".sqlite"),
	}
	h.cond = sync.NewCond(&h.mu)
	r.handles[key] = h
	return h
}

func dbNameKey(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "zotero"
	}
	var b strings.Builder
	for _, c := range name {
		switch c {
		case '/', '\\', ':':
			b.WriteByte('_')
		default:
			b.WriteRune(c)
		}
	}
	key := b.String()
	if key == "." || key == ".." || strings.HasPrefix(key, ".") {
		key = "_" + key
	}
	return key
}

func (r *dbRegistry) watchDone(p *Plugin) {
	r.watch.Do(func() {
		go func() {
			<-p.done
			r.closeAll()
		}()
	})
}

func (r *dbRegistry) closeAll() {
	r.mu.Lock()
	list := make([]*dbHandle, 0, len(r.handles))
	for _, h := range r.handles {
		list = append(list, h)
	}
	r.mu.Unlock()
	for _, h := range list {
		h.shutdown()
	}
	dbRegs.Delete(r.p)
}

func dbWord(sql string) string {
	s := strings.TrimLeftFunc(sql, unicode.IsSpace)
	for {
		if strings.HasPrefix(s, "--") {
			i := strings.IndexByte(s, '\n')
			if i < 0 {
				return ""
			}
			s = strings.TrimLeftFunc(s[i+1:], unicode.IsSpace)
			continue
		}
		if strings.HasPrefix(s, "/*") {
			i := strings.Index(s, "*/")
			if i < 0 {
				return ""
			}
			s = strings.TrimLeftFunc(s[i+2:], unicode.IsSpace)
			continue
		}
		break
	}
	i := strings.IndexFunc(s, func(c rune) bool {
		return c == '(' || unicode.IsSpace(c)
	})
	if i < 0 {
		i = len(s)
	}
	return strings.ToLower(s[:i])
}

func dbKind(word string) dbResultKind {
	switch word {
	case "select", "pragma", "explain", "with":
		return dbRowsResult
	case "insert", "replace":
		return dbInsertResult
	case "update", "delete":
		return dbChangesResult
	}
	return dbTrueResult
}

func dbMutating(word string) bool {
	switch word {
	case "select", "pragma", "explain":
		return false
	}
	return true
}

var dbNoSuchTable = regexp.MustCompile("no such table: (?:[A-Za-z0-9_]+\\.)?([^\\s]+)")

func (h *dbHandle) noteMissing(err error) {
	if err == nil {
		return
	}
	m := dbNoSuchTable.FindStringSubmatch(err.Error())
	if m == nil {
		return
	}
	name := strings.Trim(m[1], "\"'`")
	h.p.mu.Lock()
	h.p.missing["Zotero.DB 表 "+name] = true
	h.p.mu.Unlock()
}

func (h *dbHandle) nextTicket() uint64 {
	return atomic.AddUint64(&h.seq, 1)
}

func (h *dbHandle) ticket(t uint64, fn func() error) error {
	h.mu.Lock()
	defer func() {
		h.turn = t
		h.cond.Broadcast()
		h.mu.Unlock()
	}()
	for h.turn != t-1 {
		h.cond.Wait()
	}
	return fn()
}

func (h *dbHandle) openLocked() error {
	if h.gone {
		return errors.New("xpi: 数据库已永久关闭")
	}
	if h.db != nil {
		return nil
	}
	os.Remove(h.path + ".xpi-tx.tmp")
	if !h.tx.active {
		if err := dbRecover(h.path); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(h.p.dataDir, 0o755); err != nil {
		return err
	}
	db, err := sqlite.Open(context.Background(), h.path, sqlite.OpenOptions{BusyTimeout: dbBusyTimeout})
	if err != nil {
		return err
	}
	h.db = db
	h.reg.watchDone(h.p)
	return nil
}

func dbCell(v any) any {
	switch x := v.(type) {
	case []byte:
		return map[string]any{"blob": x}
	case nil, int64, float64, string:
		return v
	}
	return v
}

func dbRowsValue(rows sqlite.Rows) map[string]any {
	cols := make([]any, len(rows.Columns))
	for i, c := range rows.Columns {
		cols[i] = c
	}
	out := make([]any, len(rows.Values))
	for i, vals := range rows.Values {
		row := make([]any, len(vals))
		for j, v := range vals {
			row[j] = dbCell(v)
		}
		out[i] = row
	}
	return map[string]any{"kind": "rows", "columns": cols, "rows": out}
}

func (h *dbHandle) snapshotLocked() error {
	if !h.tx.active || h.tx.snapTaken {
		return nil
	}
	h.tx.snapTaken = true
	h.tx.snapPath = h.path + ".xpi-tx"
	tmp := h.tx.snapPath + ".tmp"
	os.Remove(tmp)
	src, err := os.Open(h.path)
	missing := os.IsNotExist(err)
	if err != nil && !missing {
		h.tx.snapTaken = false
		h.tx.snapPath = ""
		return err
	}
	dst, err := os.Create(tmp)
	if err != nil {
		if src != nil {
			src.Close()
		}
		h.tx.snapTaken = false
		h.tx.snapPath = ""
		return err
	}
	if !missing {
		if _, err := io.Copy(dst, src); err != nil {
			src.Close()
			dst.Close()
			os.Remove(tmp)
			h.tx.snapTaken = false
			h.tx.snapPath = ""
			return err
		}
		src.Close()
	}
	if err := dst.Sync(); err != nil {
		dst.Close()
		os.Remove(tmp)
		h.tx.snapTaken = false
		h.tx.snapPath = ""
		return err
	}
	if err := dst.Close(); err != nil {
		os.Remove(tmp)
		h.tx.snapTaken = false
		h.tx.snapPath = ""
		return err
	}
	if err := os.Rename(tmp, h.tx.snapPath); err != nil {
		os.Remove(tmp)
		h.tx.snapTaken = false
		h.tx.snapPath = ""
		return err
	}
	return nil
}

func dbRecover(path string) error {
	snap := path + ".xpi-tx"
	info, err := os.Stat(snap)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	os.Remove(path + "-journal")
	if info.Size() == 0 {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return os.Remove(snap)
	}
	return os.Rename(snap, path)
}

func (h *dbHandle) rollbackLocked() error {
	if h.db != nil {
		h.db.Close()
		h.db = nil
	}
	err := dbRecover(h.path)
	h.tx.snapPath = ""
	return err
}

func (h *dbHandle) queryLocked(sql string, kind dbResultKind, params []any, mutating bool) (any, error) {
	if err := h.openLocked(); err != nil {
		return nil, err
	}
	if mutating {
		if err := h.snapshotLocked(); err != nil {
			return nil, err
		}
	}
	ctx := context.Background()
	if kind == dbRowsResult {
		db := h.db
		if !mutating && dbTouchesLibrary(sql) {
			if l := h.libLocked(); l != nil {
				db = l
			}
		}
		rows, err := db.Query(ctx, sql, params...)
		if err != nil {
			return nil, err
		}
		return dbRowsValue(rows), nil
	}
	res, err := h.db.Execute(ctx, sql, params...)
	if err != nil {
		return nil, err
	}
	switch kind {
	case dbInsertResult:
		return map[string]any{"kind": "insert", "n": res.LastInsertID}, nil
	case dbChangesResult:
		return map[string]any{"kind": "changes", "n": res.Changes}, nil
	}
	return map[string]any{"kind": "ok"}, nil
}

func (h *dbHandle) query(sql string, params []any) (any, error) {
	word := dbWord(sql)
	kind := dbKind(word)
	mutating := dbMutating(word)
	t := h.nextTicket()
	var out any
	err := h.ticket(t, func() error {
		if h.tx.active {
			h.tx.began = true
		}
		var e error
		out, e = h.queryLocked(sql, kind, params, mutating)
		return e
	})
	if err != nil {
		h.noteMissing(err)
		return nil, err
	}
	return out, nil
}

func (h *dbHandle) tableExists(table string) (bool, error) {
	t := h.nextTicket()
	var found bool
	err := h.ticket(t, func() error {
		if err := h.openLocked(); err != nil {
			return err
		}
		db := h.db
		if dbIsLibraryTable(table) {
			if l := h.libLocked(); l != nil {
				db = l
			}
		}
		rows, err := db.Query(context.Background(),
			`SELECT name FROM sqlite_master WHERE type IN ('table','view') AND name = ?
			 UNION ALL SELECT name FROM sqlite_temp_master WHERE type IN ('table','view') AND name = ?`, table, table)
		if err != nil {
			return err
		}
		found = len(rows.Values) > 0
		return nil
	})
	if err != nil {
		h.noteMissing(err)
		return false, err
	}
	return found, nil
}

func (h *dbHandle) columnExists(table, column string) (bool, error) {
	t := h.nextTicket()
	var found bool
	err := h.ticket(t, func() error {
		if err := h.openLocked(); err != nil {
			return err
		}
		db := h.db
		if dbIsLibraryTable(table) {
			if l := h.libLocked(); l != nil {
				db = l
			}
		}
		rows, err := db.Query(context.Background(),
			`SELECT name FROM pragma_table_info(?) WHERE name = ?`, table, column)
		if err != nil {
			return err
		}
		found = len(rows.Values) > 0
		return nil
	})
	if err != nil {
		h.noteMissing(err)
		return false, err
	}
	return found, nil
}

func (h *dbHandle) enqueueTx() chan struct{} {
	w := make(chan struct{}, 1)
	h.txmu.Lock()
	defer h.txmu.Unlock()
	if !h.txbusy {
		h.txbusy = true
		w <- struct{}{}
		return w
	}
	h.txq = append(h.txq, w)
	return w
}

func (h *dbHandle) abandonTx(w chan struct{}) {
	h.txmu.Lock()
	for i, q := range h.txq {
		if q == w {
			h.txq = append(h.txq[:i], h.txq[i+1:]...)
			h.txmu.Unlock()
			return
		}
	}
	h.txmu.Unlock()
	h.releaseSlot()
}

func (h *dbHandle) beginTx(w chan struct{}, wait time.Duration, exclusive bool) error {
	if wait <= 0 {
		wait = dbTxWaitTimeout
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-w:
	case <-timer.C:
		h.abandonTx(w)
		return errors.New("xpi: 等待数据库事务超时")
	case <-h.p.done:
		h.abandonTx(w)
		return errors.New("xpi: 插件已停止")
	}
	t := h.nextTicket()
	err := h.ticket(t, func() error {
		h.tx = dbTx{active: true, exclusive: exclusive, id: "tx-" + strconv.FormatUint(t, 10), start: time.Now()}
		h.active.Store(true)
		h.start.Store(h.tx.start.UnixMilli())
		h.txIDv.Store(h.tx.id)
		return nil
	})
	if err != nil {
		h.releaseSlot()
		return err
	}
	return nil
}

func (h *dbHandle) releaseSlot() {
	h.txmu.Lock()
	defer h.txmu.Unlock()
	if len(h.txq) > 0 {
		w := h.txq[0]
		h.txq = h.txq[1:]
		w <- struct{}{}
		return
	}
	h.txbusy = false
}

func (h *dbHandle) endTx(ok bool) error {
	t := h.nextTicket()
	var err error
	h.ticket(t, func() error {
		if !h.tx.active {
			return nil
		}
		began := h.tx.began
		if ok {
			if h.tx.snapPath != "" {
				os.Remove(h.tx.snapPath)
			}
		} else if began {
			err = h.rollbackLocked()
		} else if h.tx.snapPath != "" {
			os.Remove(h.tx.snapPath)
		}
		h.tx = dbTx{}
		h.active.Store(false)
		h.start.Store(0)
		h.txIDv.Store("")
		return nil
	})
	h.releaseSlot()
	h.notify()
	return err
}

func (h *dbHandle) notify() {
	h.wmu.Lock()
	list := h.waiters
	h.waiters = nil
	h.wmu.Unlock()
	for _, ch := range list {
		close(ch)
	}
}

func (h *dbHandle) waitIdle() error {
	for {
		if !h.active.Load() {
			return nil
		}
		ch := make(chan struct{})
		h.wmu.Lock()
		h.waiters = append(h.waiters, ch)
		h.wmu.Unlock()
		select {
		case <-ch:
		case <-h.p.done:
			return errors.New("xpi: 插件已停止")
		}
	}
}

func (h *dbHandle) close(permanent bool) error {
	t := h.nextTicket()
	return h.ticket(t, func() error {
		if h.active.Load() {
			return errors.New("xpi: 事务进行中不能关闭数据库")
		}
		if h.db != nil {
			if err := h.db.Close(); err != nil {
				return err
			}
			h.db = nil
		}
		h.closeLibLocked()
		if permanent {
			h.gone = true
		}
		return nil
	})
}

func (h *dbHandle) shutdown() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.gone = true
	if h.db != nil {
		h.db.Close()
		h.db = nil
	}
	h.closeLibLocked()
}

func (h *dbHandle) txID() string {
	if !h.active.Load() {
		return ""
	}
	s, _ := h.txIDv.Load().(string)
	return s
}

func (h *dbHandle) txStartMs() int64 { return h.start.Load() }

func dbParam(v goja.Value) (any, error) {
	if v == nil || goja.IsUndefined(v) {
		return nil, errors.New("xpi: 数据库参数不能是 undefined")
	}
	if goja.IsNull(v) {
		return nil, nil
	}
	if o, ok := v.(*goja.Object); ok {
		if x := o.Get("int"); x != nil && !goja.IsUndefined(x) && !goja.IsNull(x) {
			return x.ToInteger(), nil
		}
		if x := o.Get("string"); x != nil && !goja.IsUndefined(x) && !goja.IsNull(x) {
			return x.String(), nil
		}
	}
	exp := v.Export()
	switch x := exp.(type) {
	case bool:
		if x {
			return int64(1), nil
		}
		return int64(0), nil
	case int64:
		return x, nil
	case float64:
		return x, nil
	case string:
		return x, nil
	case []byte:
		return x, nil
	case goja.ArrayBuffer:
		return append([]byte(nil), x.Bytes()...), nil
	}
	return nil, fmt.Errorf("xpi: 不支持的数据库参数类型 %T", exp)
}

func dbParams(v goja.Value) ([]any, error) {
	if v == nil || goja.IsUndefined(v) {
		return nil, nil
	}
	if goja.IsNull(v) {
		return []any{nil}, nil
	}
	if o, ok := v.(*goja.Object); ok && o.ClassName() == "Array" {
		n := int(o.Get("length").ToInteger())
		out := make([]any, 0, n)
		for i := 0; i < n; i++ {
			p, err := dbParam(o.Get(strconv.Itoa(i)))
			if err != nil {
				return nil, err
			}
			out = append(out, p)
		}
		return out, nil
	}
	p, err := dbParam(v)
	if err != nil {
		return nil, err
	}
	return []any{p}, nil
}

func dbWaitTimeout(v goja.Value) time.Duration {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return dbTxWaitTimeout
	}
	ms := v.ToInteger()
	if ms <= 0 {
		return dbTxWaitTimeout
	}
	return time.Duration(ms) * time.Millisecond
}

func init() {
	registerHostModule(func(p *Plugin, h *goja.Object) {
		reg := dbRegFor(p)

		h.Set("dbQuery", func(name string, sql string, params goja.Value) goja.Value {
			ps, err := dbParams(params)
			handle := reg.handleFor(name)
			if err != nil {
				return p.async(func() (any, error) { return nil, err })
			}
			return p.async(func() (any, error) { return handle.query(sql, ps) })
		})

		h.Set("dbTableExists", func(name string, table string) goja.Value {
			handle := reg.handleFor(name)
			return p.async(func() (any, error) { return handle.tableExists(table) })
		})

		h.Set("dbColumnExists", func(name string, table string, column string) goja.Value {
			handle := reg.handleFor(name)
			return p.async(func() (any, error) { return handle.columnExists(table, column) })
		})

		h.Set("dbBeginTx", func(name string, waitTimeout goja.Value, exclusive bool) goja.Value {
			handle := reg.handleFor(name)
			wait := dbWaitTimeout(waitTimeout)
			w := handle.enqueueTx()
			return p.async(func() (any, error) {
				if err := handle.beginTx(w, wait, exclusive); err != nil {
					return nil, err
				}
				return true, nil
			})
		})

		h.Set("dbEndTx", func(name string, ok bool) goja.Value {
			handle := reg.handleFor(name)
			return p.async(func() (any, error) {
				if err := handle.endTx(ok); err != nil {
					return nil, err
				}
				return true, nil
			})
		})

		h.Set("dbClose", func(name string, permanent bool) goja.Value {
			handle := reg.handleFor(name)
			return p.async(func() (any, error) {
				if err := handle.close(permanent); err != nil {
					return nil, err
				}
				return true, nil
			})
		})

		h.Set("dbInTx", func(name string) bool {
			return reg.handleFor(name).active.Load()
		})

		h.Set("dbTxID", func(name string) string {
			return reg.handleFor(name).txID()
		})

		h.Set("dbTxStart", func(name string) goja.Value {
			ms := reg.handleFor(name).txStartMs()
			if ms == 0 {
				return goja.Null()
			}
			return p.rt.ToValue(ms)
		})

		h.Set("dbWaitTx", func(name string) goja.Value {
			handle := reg.handleFor(name)
			return p.async(func() (any, error) {
				if err := handle.waitIdle(); err != nil {
					return nil, err
				}
				return true, nil
			})
		})
	})
}
