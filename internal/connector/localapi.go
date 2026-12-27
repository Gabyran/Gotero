package connector

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"

	"gotero/internal/cite"
	"gotero/internal/csl"
	zsync "gotero/internal/sync"
)

const LocalAPIVersion = 3

type SyncedSetting struct {
	Value   any `json:"value"`
	Version int `json:"version"`
}

type SettingsProvider interface {
	SyncedSettings(ctx context.Context, libraryID int) (map[string]SyncedSetting, error)
}

type syncSettingsStore interface {
	Settings(ctx context.Context, lib zsync.Library) (map[string]zsync.Setting, error)
}

var (
	serverSettingsMu sync.Mutex
	serverSettings   = map[*Server]SettingsProvider{}
)

func (s *Server) SetSettingsProvider(p SettingsProvider) {
	serverSettingsMu.Lock()
	defer serverSettingsMu.Unlock()
	if p == nil {
		delete(serverSettings, s)
		return
	}
	serverSettings[s] = p
}

func (s *Server) settingsProvider() SettingsProvider {
	serverSettingsMu.Lock()
	p := serverSettings[s]
	serverSettingsMu.Unlock()
	if p != nil {
		return p
	}
	if sp, ok := s.store.(SettingsProvider); ok {
		return sp
	}
	if sp, ok := s.prefs.(SettingsProvider); ok {
		return sp
	}
	return nil
}

type apiRoute struct {
	pattern string
	methods []string
	types   []string
	handle  handlerFunc
}

func (s *Server) apiRoutes() []apiRoute {
	all := []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}
	get := []string{http.MethodGet}
	return []apiRoute{
		{pattern: "/api/", methods: all, handle: s.handleAPIRoot},
		{pattern: "/api/schema", methods: get, handle: s.handleAPISchema},
		{pattern: "/api/itemTypes", methods: get, handle: s.handleAPIItemTypes},
		{pattern: "/api/itemFields", methods: get, handle: s.handleAPIItemFields},
		{pattern: "/api/itemTypeFields", methods: get, handle: s.handleAPIItemTypeFields},
		{pattern: "/api/itemTypeCreatorTypes", methods: get, handle: s.handleAPIItemTypeCreatorTypes},
		{pattern: "/api/creatorFields", methods: get, handle: s.handleAPICreatorFields},

		{pattern: "/api/users/:userID/settings", methods: all, handle: s.handleAPISettings},
		{pattern: "/api/users/:userID/settings/:settingKey", methods: all, handle: s.handleAPISetting},
		{pattern: "/api/users/:userID/items", methods: all, handle: s.handleAPIItems},
		{pattern: "/api/users/:userID/items/top", methods: all, handle: s.handleAPIItems},
		{pattern: "/api/users/:userID/items/:itemKey", methods: all, handle: s.handleAPIItem},
		{pattern: "/api/users/:userID/items/:itemKey/children", methods: all, handle: s.handleAPIItemChildren},
		{pattern: "/api/users/:userID/collections", methods: all, handle: s.handleAPICollections},
		{pattern: "/api/users/:userID/collections/top", methods: all, handle: s.handleAPICollections},
		{pattern: "/api/users/:userID/collections/:collectionKey", methods: all, handle: s.handleAPICollection},
		{pattern: "/api/users/:userID/collections/:collectionKey/collections", methods: all, handle: s.handleAPICollections},
		{pattern: "/api/users/:userID/tags", methods: all, handle: s.handleAPITags},
	}
}

func (s *Server) apiHeaders() map[string]string {
	version := ""
	if schema, err := DefaultSchema(); err == nil && schema != nil {
		version = schema.Version
	}
	return map[string]string{
		"Zotero-API-Version":    strconv.Itoa(LocalAPIVersion),
		"Zotero-Schema-Version": version,
		"Zotero-Server-ID":      s.serverID,
	}
}

func (s *Server) apiResp(status int, contentType string, body []byte) resp {
	return resp{status: status, contentType: contentType, headers: s.apiHeaders(), body: body}
}

func (s *Server) apiJSON(status int, v any) resp {
	out := jsonResp(status, v)
	out.headers = s.apiHeaders()
	return out
}

func (s *Server) apiText(status int, body string) resp {
	out := text(status, body)
	out.headers = s.apiHeaders()
	return out
}

func (s *Server) prepareAPI(r *request) (resp, bool) {
	if userID := r.params["userID"]; userID != "" && userID != "0" {
		if _, err := strconv.Atoi(userID); err != nil {
			return s.apiText(400, "Invalid userID\n"), true
		}
		return s.apiText(400, "Only data for the logged-in user is available locally -- use userID 0\n"), true
	}
	version := r.header.Get("Zotero-API-Version")
	if version == "" {
		version = r.query.Get("v")
	}
	if version != "" && r.pathname != "/api/" {
		if n, err := strconv.Atoi(version); err != nil || n != LocalAPIVersion {
			return s.apiText(501, "API version not implemented: "+version+"\n"), true
		}
	}
	if r.method != http.MethodGet {
		return s.apiText(501, "Local API write access is not implemented\n"), true
	}
	return resp{}, false
}

func (s *Server) handleAPIRoot(r *request) (resp, error) {
	if out, done := s.prepareAPI(r); done {
		return out, nil
	}
	return s.apiText(200, "Nothing to see here."), nil
}

func (s *Server) handleAPISchema(r *request) (resp, error) {
	if out, done := s.prepareAPI(r); done {
		return out, nil
	}
	schema, err := DefaultSchema()
	if err != nil {
		return resp{}, err
	}
	return s.apiResp(200, "application/json", schema.Raw()), nil
}

func (s *Server) handleAPIItemTypes(r *request) (resp, error) {
	if out, done := s.prepareAPI(r); done {
		return out, nil
	}
	schema, err := DefaultSchema()
	if err != nil {
		return resp{}, err
	}
	names := schema.ItemTypes()
	out := make([]map[string]string, 0, len(names))
	for _, name := range names {
		out = append(out, map[string]string{"itemType": name, "localized": name})
	}
	return s.apiJSON(200, out), nil
}

func (s *Server) handleAPIItemFields(r *request) (resp, error) {
	if out, done := s.prepareAPI(r); done {
		return out, nil
	}
	schema, err := DefaultSchema()
	if err != nil {
		return resp{}, err
	}
	names := schema.FieldNames()
	out := make([]map[string]string, 0, len(names))
	for _, name := range names {
		out = append(out, map[string]string{"field": name, "localized": name})
	}
	return s.apiJSON(200, out), nil
}

func (s *Server) handleAPIItemTypeFields(r *request) (resp, error) {
	if out, done := s.prepareAPI(r); done {
		return out, nil
	}
	schema, err := DefaultSchema()
	if err != nil {
		return resp{}, err
	}
	fields, ok := schema.FieldsFor(r.query.Get("itemType"))
	if !ok {
		return s.apiText(400, "Invalid or missing 'itemType' value"), nil
	}
	out := make([]map[string]string, 0, len(fields))
	for _, f := range fields {
		out = append(out, map[string]string{"field": f, "localized": f})
	}
	return s.apiJSON(200, out), nil
}

func (s *Server) handleAPIItemTypeCreatorTypes(r *request) (resp, error) {
	if out, done := s.prepareAPI(r); done {
		return out, nil
	}
	schema, err := DefaultSchema()
	if err != nil {
		return resp{}, err
	}
	types, ok := schema.CreatorTypesFor(r.query.Get("itemType"))
	if !ok {
		return s.apiText(400, "Invalid or missing 'itemType' value"), nil
	}
	out := make([]map[string]string, 0, len(types))
	for _, t := range types {
		out = append(out, map[string]string{"creatorType": t, "localized": t})
	}
	return s.apiJSON(200, out), nil
}

func (s *Server) handleAPICreatorFields(r *request) (resp, error) {
	if out, done := s.prepareAPI(r); done {
		return out, nil
	}
	return s.apiJSON(200, []map[string]string{
		{"field": "firstName", "localized": "First"},
		{"field": "lastName", "localized": "Last"},
		{"field": "name", "localized": "Name"},
	}), nil
}

func (s *Server) loadSettings(ctx context.Context) (map[string]SyncedSetting, int, error) {
	out := map[string]SyncedSetting{
		PrefAutomaticSnapshots:      {Value: s.automaticSnapshots(), Version: 0},
		PrefDownloadAssociatedFiles: {Value: s.downloadAssociatedFiles(), Version: 0},
		PrefAutomaticTags:           {Value: s.automaticTags(), Version: 0},
	}
	libraryID, err := s.apiLibraryID(ctx)
	if err != nil {
		libraryID = 1
	}
	if provider := s.settingsProvider(); provider != nil {
		provided, err := provider.SyncedSettings(ctx, libraryID)
		if err != nil {
			return nil, 0, err
		}
		for k, v := range provided {
			out[k] = v
		}
	} else if ss, ok := s.store.(syncSettingsStore); ok {
		stored, err := ss.Settings(ctx, zsync.Library{Type: zsync.UserLibrary, ID: int64(libraryID)})
		if err != nil {
			return nil, 0, err
		}
		for k, v := range stored {
			out[k] = SyncedSetting{Value: v.Value, Version: v.Version}
		}
	}
	maxVersion := 0
	for _, v := range out {
		if v.Version > maxVersion {
			maxVersion = v.Version
		}
	}
	return out, maxVersion, nil
}

func (s *Server) handleAPISettings(r *request) (resp, error) {
	if out, done := s.prepareAPI(r); done {
		return out, nil
	}
	settings, maxVersion, err := s.loadSettings(r.context())
	if err != nil {
		return resp{}, err
	}
	if since := r.query.Get("since"); since != "" {
		n, err := strconv.Atoi(since)
		if err != nil || n < 0 {
			return s.apiText(400, "Invalid 'since' value '"+since+"'\n"), nil
		}
		if n > 0 {
			filtered := make(map[string]SyncedSetting)
			for k, v := range settings {
				if v.Version > n {
					filtered[k] = v
				}
			}
			settings = filtered
		}
	}
	res := s.apiJSON(200, settings)
	res.headers["Last-Modified-Version"] = strconv.Itoa(maxVersion)
	return res, nil
}

func (s *Server) handleAPISetting(r *request) (resp, error) {
	if out, done := s.prepareAPI(r); done {
		return out, nil
	}
	settings, maxVersion, err := s.loadSettings(r.context())
	if err != nil {
		return resp{}, err
	}
	val, ok := settings[r.params["settingKey"]]
	if !ok {
		return s.apiText(404, "Not found"), nil
	}
	res := s.apiJSON(200, val)
	res.headers["Last-Modified-Version"] = strconv.Itoa(maxVersion)
	return res, nil
}

func (s *Server) handleAPIItems(r *request) (resp, error) {
	ctx := r.context()
	if out, done := s.prepareAPI(r); done {
		return out, nil
	}
	libraryID, err := s.apiLibraryID(ctx)
	if err != nil {
		return resp{}, err
	}
	items, err := s.store.Items(ctx, libraryID)
	if err != nil {
		return resp{}, err
	}
	if strings.HasSuffix(r.pathname, "/top") {
		items = filterItems(items, func(it Item) bool { return it.IsTopLevel() })
	}
	if itemType := r.query.Get("itemType"); itemType != "" {
		types := strings.Split(itemType, "||")
		items = filterItems(items, func(it Item) bool {
			for _, t := range types {
				if t == "-attachment" && it.Data.ItemType == ItemTypeAttachment {
					return false
				}
				if it.Data.ItemType == t {
					return true
				}
			}
			return false
		})
	}
	if q := strings.ToLower(strings.TrimSpace(r.query.Get("q"))); q != "" {
		items = filterItems(items, func(it Item) bool {
			return strings.Contains(strings.ToLower(it.Data.Title), q)
		})
	}
	return s.apiItemList(r, items)
}

func (s *Server) handleAPIItem(r *request) (resp, error) {
	ctx := r.context()
	if out, done := s.prepareAPI(r); done {
		return out, nil
	}
	libraryID, err := s.apiLibraryID(ctx)
	if err != nil {
		return resp{}, err
	}
	item, err := s.store.Item(ctx, libraryID, r.params["itemKey"])
	if err != nil {
		return s.apiText(404, "Not found"), nil
	}
	format := strings.TrimSpace(r.query.Get("format"))
	include := parseIncludeParam(r.query.Get("include"))
	if needsCSLRender(format, include) {
		return s.renderItemsCSL(ctx, r, []Item{item}, format, include, true)
	}
	return s.apiJSON(200, item), nil
}

func (s *Server) handleAPIItemChildren(r *request) (resp, error) {
	ctx := r.context()
	if out, done := s.prepareAPI(r); done {
		return out, nil
	}
	libraryID, err := s.apiLibraryID(ctx)
	if err != nil {
		return resp{}, err
	}
	if _, err := s.store.Item(ctx, libraryID, r.params["itemKey"]); err != nil {
		return s.apiText(404, "Not found"), nil
	}
	children, err := s.store.Children(ctx, libraryID, r.params["itemKey"])
	if err != nil {
		return resp{}, err
	}
	return s.apiItemList(r, children)
}

func (s *Server) handleAPICollections(r *request) (resp, error) {
	ctx := r.context()
	if out, done := s.prepareAPI(r); done {
		return out, nil
	}
	libraryID, err := s.apiLibraryID(ctx)
	if err != nil {
		return resp{}, err
	}
	colls, err := s.store.Collections(ctx, libraryID)
	if err != nil {
		return resp{}, err
	}
	if parentKey := r.params["collectionKey"]; parentKey != "" {
		colls = filterCollections(colls, func(c Collection) bool { return c.ParentKey == parentKey })
	} else if strings.HasSuffix(r.pathname, "/top") {
		colls = filterCollections(colls, func(c Collection) bool { return c.ParentKey == "" })
	}
	return s.apiCollectionList(r, colls)
}

func (s *Server) handleAPICollection(r *request) (resp, error) {
	ctx := r.context()
	if out, done := s.prepareAPI(r); done {
		return out, nil
	}
	libraryID, err := s.apiLibraryID(ctx)
	if err != nil {
		return resp{}, err
	}
	colls, err := s.store.Collections(ctx, libraryID)
	if err != nil {
		return resp{}, err
	}
	for _, c := range colls {
		if c.Key == r.params["collectionKey"] {
			return s.apiJSON(200, s.collectionJSON(c)), nil
		}
	}
	return s.apiText(404, "Not found"), nil
}

func (s *Server) handleAPITags(r *request) (resp, error) {
	ctx := r.context()
	if out, done := s.prepareAPI(r); done {
		return out, nil
	}
	libraryID, err := s.apiLibraryID(ctx)
	if err != nil {
		return resp{}, err
	}
	tags, err := s.store.Tags(ctx, libraryID)
	if err != nil {
		return resp{}, err
	}
	out := make([]map[string]any, 0, len(tags))
	for _, t := range tags {
		out = append(out, map[string]any{
			"tag":  t.Tag,
			"meta": map[string]any{"type": t.Type, "numItems": t.NumItems},
		})
	}
	return s.apiJSON(200, out), nil
}

func (s *Server) apiLibraryID(ctx context.Context) (int, error) {
	libs, err := s.store.Libraries(ctx)
	if err != nil {
		return 0, err
	}
	for _, l := range libs {
		if l.Type == LibraryTypeUser {
			return l.ID, nil
		}
	}
	if len(libs) > 0 {
		return libs[0].ID, nil
	}
	return 0, ErrNotFound
}

func (s *Server) apiItemList(r *request, items []Item) (resp, error) {
	if since := r.query.Get("since"); since != "" {
		n, err := strconv.Atoi(since)
		if err != nil {
			return s.apiText(400, "Invalid 'since' value '"+since+"'\n"), nil
		}
		if n != 0 {
			items = filterItems(items, func(it Item) bool { return it.Version > n })
		}
	}
	if err := sortItems(items, r.query.Get("sort"), r.query.Get("direction")); err != nil {
		return s.apiText(400, err.Error()+"\n"), nil
	}
	total := len(items)
	start, limit, err := page(r, total)
	if err != nil {
		return s.apiText(400, err.Error()+"\n"), nil
	}
	items = items[start:minInt(start+limit, total)]
	lastModified := 0
	for _, it := range items {
		if it.Version > lastModified {
			lastModified = it.Version
		}
	}
	format := strings.TrimSpace(r.query.Get("format"))
	include := parseIncludeParam(r.query.Get("include"))
	if needsCSLRender(format, include) {
		out, err := s.renderItemsCSL(r.context(), r, items, format, include, false)
		if err != nil {
			return resp{}, err
		}
		if out.status == 200 && format != "bib" && format != "citation" {
			out.headers["Total-Results"] = strconv.Itoa(total)
			out.headers["Last-Modified-Version"] = strconv.Itoa(lastModified)
			out.headers["Link"] = s.buildLinkHeader(r, start, limit, total)
		}
		return out, nil
	}
	out := s.apiJSON(200, items)
	out.headers["Total-Results"] = strconv.Itoa(total)
	out.headers["Last-Modified-Version"] = strconv.Itoa(lastModified)
	out.headers["Link"] = s.buildLinkHeader(r, start, limit, total)
	return out, nil
}

func parseIncludeParam(raw string) map[string]bool {
	out := map[string]bool{}
	for _, part := range strings.Split(raw, ",") {
		p := strings.TrimSpace(part)
		if p != "" {
			out[p] = true
		}
	}
	return out
}

func needsCSLRender(format string, include map[string]bool) bool {
	return format == "bib" || format == "citation" || include["bib"] || include["citation"]
}

func (s *Server) renderItemsCSL(ctx context.Context, r *request, items []Item, format string, include map[string]bool, single bool) (resp, error) {
	styleParam := strings.TrimSpace(r.query.Get("style"))
	if styleParam == "" {
		styleParam = "apa"
	}
	bundle, err := s.StyleRegistry().resolveBundle(ctx, styleParam, 0)
	if err != nil {
		return s.apiText(400, err.Error()+"\n"), nil
	}
	memStore := cite.NewMemoryStyleStore()
	for _, st := range bundle {
		if err := memStore.Put(ctx, st); err != nil {
			return resp{}, err
		}
	}
	svc := cite.NewService(cite.NewStyleManager(memStore), cite.EmbeddedLocales{}, csl.New())
	locale := strings.TrimSpace(r.query.Get("locale"))
	eng, err := svc.Acquire(ctx, bundle[0].ID, locale, "html")
	if err != nil {
		return s.apiText(400, err.Error()+"\n"), nil
	}
	conv, err := cite.NewConverter("en-US")
	if err != nil {
		return resp{}, err
	}

	cslItems := make([]map[string]any, 0, len(items))
	cslIDs := make([]string, 0, len(items))
	citeMap := make(map[string]bool, len(items))
	for _, it := range items {
		if it.Data.ItemType == ItemTypeNote || it.Data.ItemType == ItemTypeAttachment {
			continue
		}
		raw, err := json.Marshal(it)
		if err != nil {
			return resp{}, err
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			return resp{}, err
		}
		converted, err := conv.ItemToCSL(m)
		if err != nil {
			continue
		}
		cslItems = append(cslItems, converted)
		cslIDs = append(cslIDs, it.Key)
		citeMap[it.Key] = true
	}

	if len(cslItems) > 0 {
		if err := eng.Put(ctx, cslItems...); err != nil {
			return resp{}, err
		}
	}

	if format == "bib" {
		if len(cslIDs) == 0 {
			return s.apiResp(200, "text/html; charset=utf-8", []byte("")), nil
		}
		bibRes, err := eng.Bibliography(ctx, cslIDs, "html")
		if err != nil {
			return resp{}, err
		}
		return s.apiResp(200, "text/html; charset=utf-8", []byte(bibRes.Output)), nil
	}

	if format == "citation" {
		if len(cslIDs) == 0 {
			return s.apiResp(200, "text/html; charset=utf-8", []byte("")), nil
		}
		cItems := make([]cite.CitationItem, 0, len(cslIDs))
		for _, id := range cslIDs {
			cItems = append(cItems, cite.CitationItem{ID: id})
		}
		citOut, err := eng.Citation(ctx, cItems, "html")
		if err != nil {
			return resp{}, err
		}
		return s.apiResp(200, "text/html; charset=utf-8", []byte(citOut)), nil
	}

	outList := make([]map[string]any, 0, len(items))
	for _, it := range items {
		entry := map[string]any{
			"key":     it.Key,
			"version": it.Version,
			"library": it.Library,
		}
		if include["data"] {
			entry["data"] = it.Data
		}
		if include["bib"] {
			bibStr := ""
			if citeMap[it.Key] {
				if res, err := eng.Bibliography(ctx, []string{it.Key}, "html"); err == nil {
					bibStr = res.Output
				}
			}
			entry["bib"] = bibStr
		}
		if include["citation"] {
			citStr := ""
			if citeMap[it.Key] {
				if res, err := eng.Citation(ctx, []cite.CitationItem{{ID: it.Key}}, "html"); err == nil {
					citStr = res
				}
			}
			entry["citation"] = citStr
		}
		outList = append(outList, entry)
	}
	if single {
		return s.apiJSON(200, outList[0]), nil
	}
	return s.apiJSON(200, outList), nil
}

func (s *Server) apiCollectionList(r *request, colls []Collection) (resp, error) {
	total := len(colls)
	start, limit, err := page(r, total)
	if err != nil {
		return s.apiText(400, err.Error()+"\n"), nil
	}
	colls = colls[start:minInt(start+limit, total)]
	out := make([]map[string]any, 0, len(colls))
	for _, c := range colls {
		out = append(out, s.collectionJSON(c))
	}
	res := s.apiJSON(200, out)
	res.headers["Total-Results"] = strconv.Itoa(total)
	res.headers["Link"] = s.buildLinkHeader(r, start, limit, total)
	return res, nil
}

func (s *Server) collectionJSON(c Collection) map[string]any {
	return map[string]any{
		"key":     c.Key,
		"version": c.Version,
		"library": LibraryRef{Type: LibraryTypeUser, ID: c.LibraryID},
		"data": map[string]any{
			"key":              c.Key,
			"version":          c.Version,
			"name":             c.Name,
			"parentCollection": parentOrFalse(c.ParentKey),
		},
	}
}

func parentOrFalse(key string) any {
	if key == "" {
		return false
	}
	return key
}

func page(r *request, total int) (int, int, error) {
	start := 0
	if v := r.query.Get("start"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return 0, 0, invalidParam("start")
		}
		start = n
	}
	if start > total {
		start = total
	}
	limit := total - start
	if v := r.query.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return 0, 0, invalidParam("limit")
		}
		limit = n
	}
	return start, limit, nil
}

type invalidParam string

func (e invalidParam) Error() string { return "Invalid '" + string(e) + "' value" }

var itemSortFields = map[string]bool{
	"dateAdded": true, "dateModified": true, "title": true, "itemType": true, "key": true,
}

func sortItems(items []Item, field, direction string) error {
	if field == "" {
		field = "dateModified"
	}
	if !itemSortFields[field] {
		return invalidParam("sort")
	}
	desc := true
	switch direction {
	case "asc":
		desc = false
	case "desc", "":
	default:
		return invalidParam("direction")
	}
	sort.SliceStable(items, func(i, j int) bool {
		cmp := compareItems(items[i], items[j], field)
		if cmp == 0 {
			cmp = strings.Compare(items[i].Key, items[j].Key)
		}
		if desc {
			return cmp > 0
		}
		return cmp < 0
	})
	return nil
}

func compareItems(a, b Item, field string) int {
	switch field {
	case "title":
		return strings.Compare(strings.ToLower(a.Data.Title), strings.ToLower(b.Data.Title))
	case "itemType":
		return strings.Compare(a.Data.ItemType, b.Data.ItemType)
	case "key":
		return strings.Compare(a.Key, b.Key)
	case "dateAdded":
		return strings.Compare(a.Data.DateAdded, b.Data.DateAdded)
	default:
		return strings.Compare(a.Data.DateModified, b.Data.DateModified)
	}
}

func (s *Server) buildLinkHeader(r *request, start, limit, total int) string {
	if total == 0 {
		return ""
	}
	makeURL := func(st int) string {
		pairs := make([]string, 0, len(r.query)+1)
		keys := make([]string, 0, len(r.query))
		for k := range r.query {
			if k == "start" {
				continue
			}
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			for _, v := range r.query[k] {
				pairs = append(pairs, k+"="+v)
			}
		}
		if st > 0 {
			pairs = append(pairs, "start="+strconv.Itoa(st))
		}
		query := ""
		if len(pairs) > 0 {
			query = "?" + strings.Join(pairs, "&")
		}
		host := r.host
		if host == "" {
			host = s.Addr()
		}
		return "http://" + host + r.pathname + query
	}
	links := []string{"<" + makeURL(0) + `>; rel="first"`}
	if start > 0 {
		prev := start - limit
		if prev < 0 {
			prev = 0
		}
		links = append(links, "<"+makeURL(prev)+`>; rel="prev"`)
	}
	if start+limit < total {
		links = append(links, "<"+makeURL(start+limit)+`>; rel="next"`)
	}
	last := 0
	if limit > 0 {
		last = (total - 1) / limit * limit
	}
	links = append(links, "<"+makeURL(last)+`>; rel="last"`)
	return strings.Join(links, ", ")
}

func filterItems(items []Item, keep func(Item) bool) []Item {
	out := make([]Item, 0, len(items))
	for _, it := range items {
		if keep(it) {
			out = append(out, it)
		}
	}
	return out
}

func filterCollections(colls []Collection, keep func(Collection) bool) []Collection {
	out := make([]Collection, 0, len(colls))
	for _, c := range colls {
		if keep(c) {
			out = append(out, c)
		}
	}
	return out
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
