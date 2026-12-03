package connector

import (
	"net/http"
	"strings"
)

func (s *Server) match(path string) (route, map[string]string, bool) {
	if path == "/integration/macWordCommand" {
		return route{methods: []string{http.MethodGet}, handle: s.handleMacWordCommand}, nil, true
	}
	if rt, ok := s.connectorRoutes()[path]; ok {
		if strings.HasPrefix(path, "/connector/") && !s.zoteroCompatEnabled() {
			return route{}, nil, false
		}
		return rt, nil, true
	}
	for _, ar := range s.apiRoutes() {
		if params, ok := matchPattern(ar.pattern, path); ok {
			return route{methods: ar.methods, types: ar.types, handle: ar.handle}, params, true
		}
	}
	return route{}, nil, false
}

func matchPattern(pattern, path string) (map[string]string, bool) {
	ps := strings.Split(strings.Trim(pattern, "/"), "/")
	xs := strings.Split(strings.Trim(path, "/"), "/")
	if len(ps) != len(xs) {
		return nil, false
	}
	params := map[string]string{}
	for i := range ps {
		if strings.HasPrefix(ps[i], ":") {
			if xs[i] == "" {
				return nil, false
			}
			params[ps[i][1:]] = xs[i]
			continue
		}
		if ps[i] != xs[i] {
			return nil, false
		}
	}
	return params, true
}

func (s *Server) connectorRoutes() map[string]route {
	jsonTypes := []string{"application/json"}
	postJSON := func(h handlerFunc) route {
		return route{methods: []string{http.MethodPost}, types: jsonTypes, handle: h}
	}
	return map[string]route{
		"/connector/ping": {
			methods: []string{http.MethodGet, http.MethodPost},
			types:   []string{"application/json", "text/plain"},
			handle:  s.handlePing,
		},
		"/connector/getSelectedCollection": postJSON(s.handleGetSelectedCollection),
		"/connector/saveItems":             postJSON(s.handleSaveItems),
		"/connector/saveSnapshot":          postJSON(s.handleSaveSnapshot),
		"/connector/saveSingleFile": {
			methods: []string{http.MethodPost},
			types:   []string{"application/json", "multipart/form-data"},
			handle:  s.handleSaveSingleFile,
		},
		"/connector/saveAttachment":             {methods: []string{http.MethodPost}, types: []string{"*"}, handle: s.handleSaveAttachment},
		"/connector/saveStandaloneAttachment":   {methods: []string{http.MethodPost}, types: []string{"*"}, handle: s.handleSaveStandaloneAttachment},
		"/connector/getRecognizedItem":          {methods: []string{http.MethodPost}, types: []string{"*"}, handle: s.handleGetRecognizedItem},
		"/connector/hasAttachmentResolvers":     postJSON(s.handleHasAttachmentResolvers),
		"/connector/saveAttachmentFromResolver": postJSON(s.handleSaveAttachmentFromResolver),
		"/connector/updateSession":              postJSON(s.handleUpdateSession),
		"/connector/getTranslators":             postJSON(s.handleGetTranslators),
		"/connector/getTranslatorCode":          postJSON(s.handleGetTranslatorCode),
		"/connector/detect":                     postJSON(s.handleDetect),
		"/connector/import":                     {methods: []string{http.MethodPost}, types: []string{"*"}, handle: s.handleImport},
		"/connector/installStyle":               {methods: []string{http.MethodPost}, types: []string{"*"}, handle: s.handleInstallStyle},
		"/connector/getClientHostnames":         postJSON(s.handleGetClientHostnames),
		"/connector/proxies":                    postJSON(s.handleProxies),
		"/connector/delaySync":                  {methods: []string{http.MethodPost}, handle: s.handleDelaySync},
		"/connector/sessionProgress":            postJSON(s.handleSessionProgress),
		"/connector/document/execCommand":       postJSON(s.handleIntegrationUnsupported),
		"/connector/document/respond":           postJSON(s.handleIntegrationUnsupported),
		"/integration/macWordCommand":           {methods: []string{http.MethodGet}, handle: s.handleMacWordCommand},
		"/connector/sendToBack": {
			methods: []string{http.MethodGet, http.MethodPost},
			types:   jsonTypes,
			handle:  s.handleSendToBack,
		},
	}
}
