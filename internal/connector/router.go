package connector

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

const maxBodyBytes = 512 << 20

var hostRe = regexp.MustCompile(`(?i)^(?:127\.0\.0\.1|\[::1\]|localhost)(?::[0-9]+)?$`)

type request struct {
	ctx         context.Context
	method      string
	host        string
	pathname    string
	params      map[string]string
	query       url.Values
	header      http.Header
	contentType string
	json        any
	raw         []byte
	form        map[string][]byte
}

type resp struct {
	status      int
	contentType string
	headers     map[string]string
	body        []byte
}

type handlerFunc func(*request) (resp, error)

type route struct {
	methods []string
	types   []string
	handle  handlerFunc
}

type statusError struct {
	status      int
	contentType string
	body        string
}

func (e *statusError) Error() string { return e.body }

func errStatus(status int, contentType, body string) error {
	return &statusError{status: status, contentType: contentType, body: body}
}

func text(status int, body string) resp {
	return resp{status: status, contentType: "text/plain", body: []byte(body)}
}

func jsonResp(status int, v any) resp {
	b, err := json.Marshal(v)
	if err != nil {
		return resp{status: 500}
	}
	return resp{status: status, contentType: "application/json", body: b}
}

func statusOnly(status int) resp { return resp{status: status} }

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h["X-Zotero-Version"] = []string{s.cfg.Version}
	h["X-Zotero-Connector-API-Version"] = []string{strconv.Itoa(ConnectorAPIVersion)}

	if !hostRe.MatchString(r.Host) {
		writeResp(w, text(400, "Invalid Host header\n"))
		return
	}

	if r.URL.Path == "/mcp" && s.cfg.MCP != nil && s.prefs.PrefBool("mcp.enabled", false) {
		s.cfg.MCP.ServeHTTP(w, r)
		return
	}

	req := &request{
		ctx:      r.Context(),
		method:   r.Method,
		host:     r.Host,
		pathname: r.URL.Path,
		query:    r.URL.Query(),
		header:   r.Header,
		params:   map[string]string{},
	}

	rt, params, ok := s.match(req.pathname)
	if !ok {
		writeResp(w, text(404, "No endpoint found\n"))
		return
	}
	req.params = params

	if r.Method == http.MethodHead || r.Method == http.MethodOptions {
		writeResp(w, statusOnly(200))
		return
	}

	isWrite := false
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		isWrite = true
	default:
		writeResp(w, text(501, "Method not implemented\n"))
		return
	}

	if !rt.supportsMethod(r.Method) {
		writeResp(w, text(400, "Endpoint does not support method\n"))
		return
	}

	if isWrite {
		rawLength := r.Header.Get("Content-Length")
		if rawLength == "" {
			writeResp(w, text(400, "Content-length not provided\n"))
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, maxBodyBytes))
		if err != nil {
			writeResp(w, text(400, "Invalid request body\n"))
			return
		}
		req.raw = body
	}

	if s.isBrowserRequest(r) {
		closeWithoutResponse(w)
		return
	}

	if isWrite {
		req.contentType = contentTypeOf(r.Header.Get("Content-Type"))
		if req.contentType != "" {
			if !rt.supportsType(req.contentType) {
				writeResp(w, text(400, "Endpoint does not support content-type\n"))
				return
			}
			switch req.contentType {
			case "application/json":
				if len(req.raw) > 0 {
					if err := json.Unmarshal(req.raw, &req.json); err != nil {
						writeResp(w, text(400, "Invalid JSON provided\n"))
						return
					}
				}
			case "application/x-www-form-urlencoded":
				values, err := url.ParseQuery(string(req.raw))
				if err == nil {
					m := map[string]any{}
					for k, v := range values {
						if len(v) > 0 {
							m[k] = v[0]
						}
					}
					req.json = m
				}
			case "multipart/form-data":
				form, err := parseMultipart(r.Header.Get("Content-Type"), req.raw)
				if err != nil {
					writeResp(w, text(400, "Invalid multipart/form-data provided\n"))
					return
				}
				req.form = form
			}
		}
	}

	out, err := s.run(req, rt)
	if err != nil {
		if se, ok := err.(*statusError); ok {
			out = resp{status: se.status, contentType: se.contentType, body: []byte(se.body)}
		} else {
			out = resp{status: 500}
		}
	}
	writeResp(w, out)
}

func (s *Server) run(req *request, rt route) (out resp, err error) {
	defer func() {
		if r := recover(); r != nil {
			out = resp{status: 500}
			err = nil
		}
	}()
	return rt.handle(req)
}

func (s *Server) isBrowserRequest(r *http.Request) bool {
	ua := r.Header.Get("User-Agent")
	isBrowser := strings.HasPrefix(ua, "Mozilla/") || r.Header.Get("Origin") != ""
	if !isBrowser {
		return false
	}
	if r.Header.Get("X-Zotero-Connector-API-Version") != "" {
		return false
	}
	if r.Header.Get("Zotero-Allowed-Request") != "" {
		return false
	}
	if strings.HasPrefix(r.URL.Path, "/test/") {
		return false
	}
	if r.URL.Path == "/connector/ping" && r.Header.Get("Sec-Fetch-Mode") == "navigate" {
		return false
	}
	return true
}

func closeWithoutResponse(w http.ResponseWriter) {
	hijacker, ok := w.(http.Hijacker)
	if !ok {
		return
	}
	conn, _, err := hijacker.Hijack()
	if err != nil {
		return
	}
	_ = conn.Close()
}

func writeResp(w http.ResponseWriter, r resp) {
	if r.contentType != "" {
		w.Header().Set("Content-Type", r.contentType)
	}
	for k, v := range r.headers {
		w.Header().Set(k, v)
	}
	if r.status == 0 {
		r.status = 200
	}
	w.WriteHeader(r.status)
	if len(r.body) > 0 && r.status != 204 && r.status != 304 {
		_, _ = w.Write(r.body)
	}
}

func contentTypeOf(header string) string {
	if header == "" {
		return ""
	}
	ct, _, err := mime.ParseMediaType(header)
	if err != nil {
		return strings.TrimSpace(strings.Split(header, ";")[0])
	}
	return ct
}

func (r route) supportsMethod(method string) bool {
	for _, m := range r.methods {
		if m == method {
			return true
		}
	}
	return false
}

func (r route) supportsType(ct string) bool {
	if len(r.types) == 0 {
		return true
	}
	for _, t := range r.types {
		if t == "*" || t == ct {
			return true
		}
	}
	return false
}

func parseMultipart(header string, body []byte) (map[string][]byte, error) {
	_, params, err := mime.ParseMediaType(header)
	if err != nil {
		return nil, err
	}
	boundary := params["boundary"]
	if boundary == "" {
		return nil, errBadBoundary
	}
	reader := multipart.NewReader(bytes.NewReader(body), boundary)
	out := map[string][]byte{}
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		name := part.FormName()
		if name == "" {
			part.Close()
			continue
		}
		data, err := io.ReadAll(part)
		part.Close()
		if err != nil {
			return nil, err
		}
		out[name] = data
	}
	return out, nil
}

var errBadBoundary = &statusError{status: 400}
