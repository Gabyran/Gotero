package xpi

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"
)

const (
	netBodyLimit  = 512 << 20
	netUserAgent  = "Zotero/8.0"
	netBodyTooBig = "xpi: 响应体超过 512MB 上限"
)

var errNetRedirect = errors.New("xpi: 不允许重定向")

type netState struct {
	mu      sync.Mutex
	client  *http.Client
	jar     http.CookieJar
	cancels map[string]context.CancelFunc
}

var netStates sync.Map

func netStateFor(p *Plugin) *netState {
	if v, ok := netStates.Load(p); ok {
		return v.(*netState)
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		jar = nil
	}
	st := &netState{
		jar:     jar,
		cancels: map[string]context.CancelFunc{},
		client: &http.Client{
			Jar: jar,
			Transport: &http.Transport{
				Proxy:                 http.ProxyFromEnvironment,
				DialContext:           (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
				ForceAttemptHTTP2:     true,
				MaxIdleConns:          16,
				IdleConnTimeout:       90 * time.Second,
				TLSHandshakeTimeout:   15 * time.Second,
				ExpectContinueTimeout: time.Second,
			},
		},
	}
	v, _ := netStates.LoadOrStore(p, st)
	return v.(*netState)
}

func (s *netState) track(id string, cancel context.CancelFunc) {
	if id == "" {
		return
	}
	s.mu.Lock()
	s.cancels[id] = cancel
	s.mu.Unlock()
}

func (s *netState) untrack(id string) {
	if id == "" {
		return
	}
	s.mu.Lock()
	delete(s.cancels, id)
	s.mu.Unlock()
}

func (s *netState) abort(id string) {
	if id == "" {
		return
	}
	s.mu.Lock()
	cancel := s.cancels[id]
	delete(s.cancels, id)
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

type netSpec struct {
	id          string
	method      string
	url         string
	headers     [][2]string
	body        []byte
	hasBody     bool
	timeout     time.Duration
	redirect    string
	credentials string
}

type netResult struct {
	status     int
	statusText string
	url        string
	redirected bool
	headers    map[string][]string
	body       []byte
	errKind    string
	errMsg     string
	timeoutMs  int64
}

func init() {
	registerHostModule(func(p *Plugin, h *goja.Object) {
		h.Set("netDo", func(call goja.FunctionCall) goja.Value {
			spec := netSpecFromCall(p.rt, call)
			return p.netAsync(func() (any, error) {
				return netPerform(p, spec), nil
			})
		})
		h.Set("netDoSync", func(call goja.FunctionCall) goja.Value {
			spec := netSpecFromCall(p.rt, call)
			return netPerform(p, spec).toJS(p.rt)
		})
		h.Set("netAbort", func(id string) {
			netStateFor(p).abort(id)
		})
	})
}

func (p *Plugin) netAsync(work func() (any, error)) goja.Value {
	pr, resolve, reject := p.rt.NewPromise()
	go func() {
		v, err := safeWork(work)
		p.enqueue(func() {
			if err != nil {
				if e, nerr := p.rt.New(p.rt.Get("Error"), p.rt.ToValue(jsError(err).Error())); nerr == nil {
					reject(e)
				} else {
					reject(p.rt.ToValue(jsError(err).Error()))
				}
				return
			}
			res, ok := v.(*netResult)
			if !ok || res == nil {
				reject(p.rt.ToValue("xpi: 网络请求失败"))
				return
			}
			resolve(res.toJS(p.rt))
		})
	}()
	return p.rt.ToValue(pr)
}

func netSpecFromCall(rt *goja.Runtime, call goja.FunctionCall) *netSpec {
	s := &netSpec{method: "GET", redirect: "follow", credentials: "same-origin"}
	arg := call.Argument(0)
	if arg == nil || goja.IsUndefined(arg) || goja.IsNull(arg) {
		return s
	}
	o := arg.ToObject(rt)
	if o == nil {
		return s
	}
	s.id = netString(o.Get("id"))
	if m := netString(o.Get("method")); m != "" {
		s.method = strings.ToUpper(m)
	}
	s.url = netString(o.Get("url"))
	s.redirect = netString(o.Get("redirect"))
	if s.redirect == "" {
		s.redirect = "follow"
	}
	if c := netString(o.Get("credentials")); c != "" {
		s.credentials = c
	}
	if hv := o.Get("headers"); hv != nil && !goja.IsUndefined(hv) && !goja.IsNull(hv) {
		if ho := hv.ToObject(rt); ho != nil {
			for _, k := range ho.Keys() {
				s.headers = append(s.headers, [2]string{k, netHeaderValue(ho.Get(k))})
			}
		}
	}
	if b, ok := netValueBytes(o.Get("body")); ok {
		s.body = b
		s.hasBody = true
	}
	if tv := o.Get("timeout"); tv != nil && !goja.IsUndefined(tv) && !goja.IsNull(tv) {
		if ms := tv.ToInteger(); ms > 0 {
			s.timeout = time.Duration(ms) * time.Millisecond
		}
	}
	return s
}

func netString(v goja.Value) string {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return ""
	}
	return v.String()
}

func netHeaderValue(v goja.Value) string {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return ""
	}
	if o, ok := v.(*goja.Object); ok {
		if n := o.Get("length"); n != nil && !goja.IsUndefined(n) && !goja.IsNull(n) {
			count := int(n.ToInteger())
			parts := make([]string, 0, count)
			for i := 0; i < count; i++ {
				parts = append(parts, o.Get(strconv.Itoa(i)).String())
			}
			return strings.Join(parts, ", ")
		}
	}
	return v.String()
}

func netValueBytes(v goja.Value) ([]byte, bool) {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return nil, false
	}
	switch b := v.Export().(type) {
	case string:
		return []byte(b), true
	case []byte:
		return append([]byte(nil), b...), true
	case goja.ArrayBuffer:
		return append([]byte(nil), b.Bytes()...), true
	}
	return nil, false
}

func netPerform(p *Plugin, s *netSpec) *netResult {
	res := &netResult{url: s.url, headers: map[string][]string{}, body: []byte{}}
	st := netStateFor(p)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		select {
		case <-p.done:
			cancel()
			netStates.Delete(p)
		case <-ctx.Done():
		}
	}()
	st.track(s.id, cancel)
	defer func() {
		st.untrack(s.id)
		cancel()
	}()

	reqCtx := ctx
	if s.timeout > 0 {
		var cancelTimeout context.CancelFunc
		reqCtx, cancelTimeout = context.WithTimeout(ctx, s.timeout)
		defer cancelTimeout()
	}

	var body io.Reader
	if s.hasBody {
		body = bytes.NewReader(s.body)
	}
	req, err := http.NewRequestWithContext(reqCtx, s.method, s.url, body)
	if err != nil {
		return netFail(res, "network", err.Error(), s)
	}
	for _, h := range s.headers {
		if h[0] == "" {
			continue
		}
		req.Header.Set(h[0], h[1])
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", netUserAgent)
	}

	c := *st.client
	if s.credentials == "omit" {
		c.Jar = nil
	}
	switch s.redirect {
	case "error":
		c.CheckRedirect = func(*http.Request, []*http.Request) error { return errNetRedirect }
	case "manual":
		c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}

	resp, err := c.Do(req)
	if err != nil {
		switch {
		case errors.Is(err, errNetRedirect):
			return netFail(res, "redirect", err.Error(), s)
		case isTimeoutError(err, reqCtx):
			return netFail(res, "timeout", err.Error(), s)
		case ctx.Err() != nil:
			return netFail(res, "aborted", err.Error(), s)
		case isSecurityError(err):
			return netFail(res, "security", err.Error(), s)
		default:
			return netFail(res, "network", err.Error(), s)
		}
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, netBodyLimit+1))
	if err != nil {
		switch {
		case isTimeoutError(err, reqCtx):
			return netFail(res, "timeout", err.Error(), s)
		case ctx.Err() != nil:
			return netFail(res, "aborted", err.Error(), s)
		default:
			return netFail(res, "network", err.Error(), s)
		}
	}
	if len(raw) > netBodyLimit {
		return netFail(res, "network", netBodyTooBig, s)
	}

	final := s.url
	if resp.Request != nil && resp.Request.URL != nil {
		final = resp.Request.URL.String()
	}
	res.status = resp.StatusCode
	res.statusText = netStatusText(resp)
	res.url = final
	res.redirected = final != s.url
	res.headers = resp.Header
	res.body = raw
	return res
}

func netFail(res *netResult, kind, msg string, s *netSpec) *netResult {
	res.errKind = kind
	res.errMsg = msg
	if kind == "timeout" {
		res.timeoutMs = int64(s.timeout / time.Millisecond)
	}
	return res
}

func netStatusText(resp *http.Response) string {
	if i := strings.IndexByte(resp.Status, ' '); i >= 0 {
		return resp.Status[i+1:]
	}
	return ""
}

func isTimeoutError(err error, ctx context.Context) bool {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return true
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return true
	}
	return errors.Is(err, context.DeadlineExceeded)
}

func isSecurityError(err error) bool {
	var certErr *tls.CertificateVerificationError
	if errors.As(err, &certErr) {
		return true
	}
	var unknown x509.UnknownAuthorityError
	if errors.As(err, &unknown) {
		return true
	}
	var hostname x509.HostnameError
	if errors.As(err, &hostname) {
		return true
	}
	var invalid x509.CertificateInvalidError
	if errors.As(err, &invalid) {
		return true
	}
	var record tls.RecordHeaderError
	if errors.As(err, &record) {
		return true
	}
	return strings.Contains(strings.ToLower(err.Error()), "certificate")
}

func (r *netResult) toJS(rt *goja.Runtime) goja.Value {
	o := rt.NewObject()
	o.Set("status", r.status)
	o.Set("statusText", r.statusText)
	o.Set("url", r.url)
	o.Set("redirected", r.redirected)
	body := r.body
	if body == nil {
		body = []byte{}
	}
	o.Set("body", rt.NewArrayBuffer(body))
	headers := rt.NewObject()
	for name, values := range r.headers {
		headers.Set(name, rt.ToValue(values))
	}
	o.Set("headers", headers)
	o.Set("errorKind", r.errKind)
	o.Set("errorMessage", r.errMsg)
	o.Set("timeoutMs", r.timeoutMs)
	return o
}
