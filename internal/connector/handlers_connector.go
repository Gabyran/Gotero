package connector

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

func jsonMap(r *request) map[string]any {
	if m, ok := r.json.(map[string]any); ok {
		return m
	}
	return nil
}

func jsonString(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}

func (s *Server) handlePing(r *request) (resp, error) {
	if r.method == http.MethodGet {
		return resp{
			status:      200,
			contentType: "text/html",
			body:        []byte("<!DOCTYPE html><html><body>Zotero is running</body></html>"),
		}, nil
	}
	all, sorted, err := s.translators().Hashes(r.context())
	if err != nil {
		return resp{}, err
	}
	prefs := map[string]any{
		"automaticSnapshots":                s.automaticSnapshots(),
		"downloadAssociatedFiles":           s.downloadAssociatedFiles(),
		"supportsAttachmentUpload":          true,
		"supportsTagsAutocomplete":          true,
		"googleDocsAddNoteEnabled":          true,
		"googleDocsAddAnnotationEnabled":    true,
		"canUserAddNote":                    true,
		"googleDocsCitationExplorerEnabled": false,
		"translatorsHash":                   all,
		"sortedTranslatorHash":              sorted,
	}
	body := map[string]any{"prefs": prefs}
	return jsonResp(200, body), nil
}

func (s *Server) checkConnectorVersion(r *request) (resp, bool) {
	v := r.header.Get("X-Zotero-Connector-API-Version")
	if v == "" {
		return resp{}, false
	}
	n, err := strconv.Atoi(v)
	if err != nil || n >= ConnectorAPIVersion {
		return resp{}, false
	}
	return jsonResp(400, map[string]string{"error": "CONNECTOR_VERSION_OUTDATED"}), true
}

func (s *Server) handleGetSelectedCollection(r *request) (resp, error) {
	ctx := r.context()
	allowReadOnly := true
	if data := jsonMap(r); data != nil {
		if _, ok := data["switchToReadableLibrary"]; ok {
			allowReadOnly = !jsonBool(data, "switchToReadableLibrary")
		}
	}
	target, err := s.saveTarget(ctx, allowReadOnly, true)
	if err != nil {
		return resp{}, err
	}

	out := map[string]any{
		"libraryID":       target.Library.ID,
		"libraryName":     target.Library.Name,
		"libraryEditable": target.Library.Editable,
		"filesEditable":   target.Library.FilesEditable,
		"editable":        target.Editable,
	}
	if target.Collection != nil {
		out["id"] = target.Collection.ID
		out["name"] = target.Collection.Name
	} else {
		out["id"] = nil
		out["name"] = target.Library.Name
	}

	targets := []map[string]any{}
	tagMap := map[string]any{}
	libs, err := s.store.Libraries(ctx)
	if err != nil {
		return resp{}, err
	}
	for _, lib := range libs {
		if !lib.Editable {
			continue
		}
		tags, err := s.store.Tags(ctx, lib.ID)
		if err != nil {
			return resp{}, err
		}
		tagList := make([]map[string]any, 0, len(tags))
		for _, t := range tags {
			tagList = append(tagList, map[string]any{"tag": t.Tag, "type": t.Type})
		}
		tagMap[lib.TreeViewID()] = tagList
		targets = append(targets, map[string]any{
			"id":            lib.TreeViewID(),
			"name":          lib.Name,
			"filesEditable": lib.FilesEditable,
			"level":         0,
		})
		colls, err := s.store.Collections(ctx, lib.ID)
		if err != nil {
			return resp{}, err
		}
		for _, c := range colls {
			level := c.Level
			if level == 0 {
				level = 1
			}
			targets = append(targets, map[string]any{
				"id":            c.TreeViewID(),
				"name":          c.Name,
				"filesEditable": lib.FilesEditable,
				"level":         level,
			})
		}
	}
	out["targets"] = targets
	out["tags"] = tagMap
	return jsonResp(200, out), nil
}

func (s *Server) handleSaveItems(r *request) (resp, error) {
	if out, outdated := s.checkConnectorVersion(r); outdated {
		return out, nil
	}
	ctx := r.context()
	data := jsonMap(r)
	if data == nil {
		return text(400, "Invalid JSON provided\n"), nil
	}

	sessionID := jsonString(data, "sessionID")
	session, err := s.sessions.Create(sessionID, "saveItems")
	if err != nil {
		return jsonResp(409, map[string]string{"error": "SESSION_EXISTS"}), nil
	}
	session.URI = jsonString(data, "uri")
	if proxy, ok := data["proxy"].(map[string]any); ok {
		session.Proxy = proxy
	}

	target, err := s.saveTarget(ctx, true, true)
	if err != nil {
		s.sessions.Remove(session.ID)
		return resp{}, err
	}
	if err := session.Update(ctx, s.store, s.selection(), target.TreeViewID(), nil, ""); err != nil {
		s.sessions.Remove(session.ID)
		return resp{}, err
	}
	if !target.Library.Editable {
		s.sessions.Remove(session.ID)
		return jsonResp(500, map[string]any{"libraryEditable": false}), nil
	}

	datas, keys, notes, err := decodeConnectorItems(data)
	if err != nil {
		s.sessions.Remove(session.ID)
		return text(400, "Invalid items provided\n"), nil
	}
	for i := range datas {
		datas[i].Collections = collectionKeys(target)
		if datas[i].URL != "" {
			datas[i].URL = Deproxify(datas[i].URL, session.Proxy)
		}
	}
	s.applyTagTypes(datas)
	saved, err := s.store.SaveItems(ctx, target.Library.ID, datas)
	if err != nil {
		s.sessions.Remove(session.ID)
		return resp{}, err
	}
	var noteItems []ItemData
	for i := range saved {
		session.AddItem(keys[i], saved[i])
		for _, note := range notes[i] {
			if strings.TrimSpace(note) == "" {
				continue
			}
			noteItems = append(noteItems, ItemData{
				ItemType:   ItemTypeNote,
				ParentItem: saved[i].Key,
				Note:       note,
			})
		}
	}
	if len(noteItems) > 0 {
		if _, err := s.store.SaveItems(ctx, target.Library.ID, noteItems); err != nil {
			s.sessions.Remove(session.ID)
			return resp{}, err
		}
	}
	return statusOnly(201), nil
}

func decodeConnectorItems(data map[string]any) ([]ItemData, []string, [][]string, error) {
	raw, ok := data["items"].([]any)
	if !ok {
		return nil, nil, nil, fmt.Errorf("items missing")
	}
	datas := make([]ItemData, 0, len(raw))
	keys := make([]string, 0, len(raw))
	notes := make([][]string, 0, len(raw))
	for i, entry := range raw {
		m, ok := entry.(map[string]any)
		if !ok {
			return nil, nil, nil, fmt.Errorf("item %d invalid", i)
		}
		b, err := json.Marshal(m)
		if err != nil {
			return nil, nil, nil, err
		}
		var d ItemData
		if err := json.Unmarshal(b, &d); err != nil {
			return nil, nil, nil, err
		}
		delete(d.Extra, "id")
		delete(d.Extra, "attachments")
		delete(d.Extra, "sessionID")
		delete(d.Extra, "notes")
		var itemNotes []string
		if rawNotes, ok := m["notes"].([]any); ok {
			for _, n := range rawNotes {
				if noteMap, ok := n.(map[string]any); ok {
					if text, ok := noteMap["note"].(string); ok && text != "" {
						itemNotes = append(itemNotes, text)
					}
				}
			}
		}
		key := ""
		if v, ok := m["id"].(string); ok {
			key = v
		}
		if key == "" {
			key = strconv.Itoa(i + 1)
		}
		datas = append(datas, d)
		keys = append(keys, key)
		notes = append(notes, itemNotes)
	}
	return datas, keys, notes, nil
}

func (s *Server) handleSaveSnapshot(r *request) (resp, error) {
	if out, outdated := s.checkConnectorVersion(r); outdated {
		return out, nil
	}
	ctx := r.context()
	data := jsonMap(r)
	if data == nil {
		return text(400, "Invalid JSON provided\n"), nil
	}
	session, err := s.sessions.Create(jsonString(data, "sessionID"), "saveSnapshot")
	if err != nil {
		return jsonResp(409, map[string]string{"error": "SESSION_EXISTS"}), nil
	}
	session.URI = jsonString(data, "url")
	target, err := s.saveTarget(ctx, true, true)
	if err != nil {
		s.sessions.Remove(session.ID)
		return resp{}, err
	}
	if err := session.Update(ctx, s.store, s.selection(), target.TreeViewID(), nil, ""); err != nil {
		s.sessions.Remove(session.ID)
		return resp{}, err
	}
	if !target.Library.Editable {
		s.sessions.Remove(session.ID)
		return jsonResp(500, map[string]any{"libraryEditable": false}), nil
	}

	url := jsonString(data, "url")
	title := jsonString(data, "title")
	if title == "" {
		title = url
	}
	itemData := ItemData{
		ItemType:    "webpage",
		Title:       title,
		URL:         url,
		AccessDate:  nowSQL(),
		Collections: collectionKeys(target),
	}
	saved, err := s.store.SaveItems(ctx, target.Library.ID, []ItemData{itemData})
	if err != nil {
		s.sessions.Remove(session.ID)
		return resp{}, err
	}
	session.AddItem(url, saved[0])
	return statusOnly(201), nil
}

func (s *Server) handleSaveSingleFile(r *request) (resp, error) {
	ctx := r.context()
	var (
		sessionID string
		url       string
		title     string
		content   []byte
		itemKeys  []string
	)
	switch {
	case r.form != nil:
		sessionID = string(r.form["sessionID"])
		url = string(r.form["url"])
		title = string(r.form["title"])
		content = r.form["snapshotContent"]
		if content == nil {
			content = r.form["binary-snapshotContent"]
		}
	case r.json != nil:
		data := jsonMap(r)
		if data == nil {
			return text(400, "Invalid JSON provided\n"), nil
		}
		sessionID = jsonString(data, "sessionID")
		url = jsonString(data, "url")
		title = jsonString(data, "title")
		if c, ok := data["snapshotContent"].(string); ok {
			content = []byte(c)
		}
		if items, ok := data["items"].([]any); ok {
			for _, it := range items {
				if m, ok := it.(map[string]any); ok {
					itemKeys = append(itemKeys, jsonString(m, "id"))
				}
			}
		}
	default:
		return text(400, "Invalid JSON provided\n"), nil
	}

	if sessionID == "" {
		return jsonResp(400, map[string]string{"error": "SESSION_ID_NOT_PROVIDED"}), nil
	}
	session, ok := s.sessions.Get(sessionID)
	if !ok {
		return jsonResp(400, map[string]string{"error": "SESSION_NOT_FOUND"}), nil
	}
	target, err := s.saveTarget(ctx, true, true)
	if err != nil {
		return resp{}, err
	}
	if !target.Library.FilesEditable {
		return text(200, "Library files are not editable."), nil
	}
	if !s.automaticSnapshots() {
		return statusOnly(201), nil
	}

	var parent Item
	switch session.Action {
	case "saveSnapshot":
		parent, ok = session.Item(url)
	case "saveItems":
		key := ""
		if len(itemKeys) > 0 {
			key = itemKeys[0]
		}
		if key == "" {
			keys := session.ConnectorKeys()
			if len(keys) > 0 {
				key = keys[0]
			}
		}
		parent, ok = session.Item(key)
	}
	if !ok {
		return jsonResp(400, map[string]string{"error": "PARENT_ITEM_NOT_FOUND"}), nil
	}

	if title == "" {
		title = parent.Data.Title
	}
	attachment, err := s.storeAttachment(ctx, parent, attachmentMeta{
		Title:       title,
		URL:         url,
		ContentType: "text/html",
	}, content)
	if err != nil {
		return resp{}, err
	}
	_ = attachment
	return statusOnly(201), nil
}

func (s *Server) handleSaveAttachment(r *request) (resp, error) {
	ctx := r.context()
	meta, err := parseAttachmentMeta(r)
	if err != nil {
		return jsonResp(400, map[string]string{"error": "METADATA_NOT_PROVIDED"}), nil
	}
	sessionID := meta.SessionID
	if sessionID == "" {
		sessionID = r.query.Get("sessionID")
	}
	if sessionID == "" {
		return jsonResp(400, map[string]string{"error": "SESSION_ID_NOT_PROVIDED"}), nil
	}
	session, ok := s.sessions.Get(sessionID)
	if !ok {
		return jsonResp(400, map[string]string{"error": "SESSION_NOT_FOUND"}), nil
	}
	target, err := s.saveTarget(ctx, true, true)
	if err != nil {
		return resp{}, err
	}
	if !target.Library.FilesEditable {
		return text(200, "Library files are not editable."), nil
	}
	parent, ok := session.Item(meta.ParentItemID)
	if !ok {
		return jsonResp(400, map[string]string{"error": "PARENT_ITEM_NOT_FOUND"}), nil
	}
	if _, err := s.storeAttachment(ctx, parent, meta, r.raw); err != nil {
		return resp{}, err
	}
	return statusOnly(201), nil
}

func (s *Server) handleSaveStandaloneAttachment(r *request) (resp, error) {
	ctx := r.context()
	meta, err := parseAttachmentMeta(r)
	if err != nil {
		return jsonResp(400, map[string]string{"error": "METADATA_NOT_PROVIDED"}), nil
	}
	sessionID := meta.SessionID
	if sessionID == "" {
		sessionID = r.query.Get("sessionID")
	}
	if sessionID == "" {
		return jsonResp(400, map[string]string{"error": "SESSION_ID_NOT_PROVIDED"}), nil
	}
	session, err := s.sessions.Create(sessionID, "saveStandaloneAttachment")
	if err != nil {
		return jsonResp(409, map[string]string{"error": "SESSION_EXISTS"}), nil
	}
	target, err := s.saveTarget(ctx, false, false)
	if err != nil {
		s.sessions.Remove(session.ID)
		return resp{}, err
	}
	if err := session.Update(ctx, s.store, s.selection(), target.TreeViewID(), nil, ""); err != nil {
		s.sessions.Remove(session.ID)
		return resp{}, err
	}
	if !target.Library.FilesEditable {
		s.sessions.Remove(session.ID)
		return text(500, "Library files are not editable."), nil
	}

	attachment, err := s.storeStandaloneAttachment(ctx, target, meta, r.raw)
	if err != nil {
		s.sessions.Remove(session.ID)
		return resp{}, err
	}
	session.AddItem(meta.URL, attachment)

	canRecognize := s.recognizer().CanRecognize(ctx, attachment)
	if canRecognize {
		session.StartRecognition()
		go s.autoRecognize(session, attachment)
	} else {
		session.FinishRecognition(nil)
	}
	return jsonResp(201, map[string]any{"canRecognize": canRecognize}), nil
}

func (s *Server) handleGetRecognizedItem(r *request) (resp, error) {
	data := jsonMap(r)
	sessionID := jsonString(data, "sessionID")
	if sessionID == "" {
		return jsonResp(400, map[string]string{"error": "SESSION_ID_NOT_PROVIDED"}), nil
	}
	session, ok := s.sessions.Get(sessionID)
	if !ok {
		return jsonResp(400, map[string]string{"error": "SESSION_NOT_FOUND"}), nil
	}
	ctx, cancel := context.WithTimeout(r.context(), 60*time.Second)
	defer cancel()
	item, ok := session.WaitRecognition(ctx)
	if !ok {
		return statusOnly(204), nil
	}
	return jsonResp(200, map[string]string{
		"title":    item.Data.Title,
		"itemType": item.Data.ItemType,
	}), nil
}

func (s *Server) handleHasAttachmentResolvers(r *request) (resp, error) {
	data := jsonMap(r)
	session, ok := s.sessions.Get(jsonString(data, "sessionID"))
	if !ok {
		return jsonResp(400, map[string]string{"error": "SESSION_NOT_FOUND"}), nil
	}
	item, ok := session.Item(jsonString(data, "itemID"))
	if !ok {
		return jsonResp(400, map[string]string{"error": "ITEM_NOT_FOUND"}), nil
	}
	resolvers, err := s.resolvers.Resolvers(r.context(), item)
	if err != nil {
		return resp{}, err
	}
	return jsonResp(200, len(resolvers) > 0), nil
}

func (s *Server) handleSaveAttachmentFromResolver(r *request) (resp, error) {
	ctx := r.context()
	data := jsonMap(r)
	session, ok := s.sessions.Get(jsonString(data, "sessionID"))
	if !ok {
		return jsonResp(400, map[string]string{"error": "SESSION_NOT_FOUND"}), nil
	}
	item, ok := session.Item(jsonString(data, "itemID"))
	if !ok {
		return jsonResp(400, map[string]string{"error": "ITEM_NOT_FOUND"}), nil
	}
	if !s.downloadAssociatedFiles() {
		return text(200, "Downloading associated files is turned off\n"), nil
	}
	resolvers, err := s.resolvers.Resolvers(ctx, item)
	if err != nil {
		return resp{}, err
	}
	attachment, err := s.resolvers.SaveFromResolver(ctx, item, resolvers)
	if err != nil || attachment.Key == "" {
		return text(500, "Failed to save an attachment"), nil
	}
	return text(201, attachment.Data.Title), nil
}

func (s *Server) handleUpdateSession(r *request) (resp, error) {
	ctx := r.context()
	data := jsonMap(r)
	sessionID := jsonString(data, "sessionID")
	if sessionID == "" {
		return jsonResp(400, map[string]string{"error": "SESSION_ID_NOT_PROVIDED"}), nil
	}
	session, ok := s.sessions.Get(sessionID)
	if !ok {
		return jsonResp(400, map[string]string{"error": "SESSION_NOT_FOUND"}), nil
	}
	targetID := jsonString(data, "target")
	kind, _, err := treeViewIDKind(targetID)
	if err != nil {
		return jsonResp(400, map[string]string{"error": "INVALID_TARGET"}), nil
	}
	if kind == "C" {
		if _, err := s.store.ResolveTarget(ctx, targetID); err != nil {
			return jsonResp(400, map[string]string{"error": "COLLECTION_NOT_FOUND"}), nil
		}
	}
	tags := jsonStringSlice(data["tags"])
	note := jsonString(data, "note")
	if err := session.Update(ctx, s.store, s.selection(), targetID, tags, note); err != nil {
		if err == ErrNotFound || err == ErrBadTarget {
			return jsonResp(400, map[string]string{"error": "COLLECTION_NOT_FOUND"}), nil
		}
		return resp{}, err
	}
	return jsonResp(200, map[string]any{}), nil
}

func (s *Server) handleGetTranslators(r *request) (resp, error) {
	ctx := r.context()
	var (
		list []Translator
		err  error
	)
	if url := jsonString(jsonMap(r), "url"); url != "" {
		list, err = s.translators().WebTranslators(ctx, url)
	} else {
		list, err = s.translators().All(ctx)
	}
	if err != nil {
		return resp{}, err
	}
	if list == nil {
		list = []Translator{}
	}
	return jsonResp(200, list), nil
}

func (s *Server) handleGetTranslatorCode(r *request) (resp, error) {
	id := jsonString(jsonMap(r), "translatorID")
	code, err := s.translators().Code(r.context(), id)
	if err != nil {
		return text(404, "Translator not found\n"), nil
	}
	return resp{status: 200, contentType: "application/javascript", body: []byte(code)}, nil
}

func (s *Server) handleDetect(r *request) (resp, error) {
	data := jsonMap(r)
	ctx := r.context()
	var (
		list []Translator
		err  error
	)
	if s.detector != nil {
		list, err = s.detector.Detect(ctx, jsonString(data, "uri"), jsonString(data, "html"), jsonString(data, "cookie"))
	} else {
		list, err = s.translators().WebTranslators(ctx, jsonString(data, "uri"))
	}
	if err != nil {
		return resp{}, err
	}
	if list == nil {
		list = []Translator{}
	}
	return jsonResp(200, list), nil
}

func (s *Server) handleImport(r *request) (resp, error) {
	if s.importer == nil {
		return text(400, "No import translator available\n"), nil
	}
	ctx := r.context()
	var in string
	if body, ok := r.json.(string); ok {
		in = body
	} else {
		in = string(r.raw)
	}
	items, err := s.importer.Import(ctx, in)
	if err != nil || len(items) == 0 {
		return text(400, "No import translator available\n"), nil
	}
	session, err := s.sessions.Create(r.query.Get("session"), "import")
	if err != nil {
		return jsonResp(409, map[string]string{"error": "SESSION_EXISTS"}), nil
	}
	target, err := s.saveTarget(ctx, true, true)
	if err != nil {
		s.sessions.Remove(session.ID)
		return resp{}, err
	}
	if err := session.Update(ctx, s.store, s.selection(), target.TreeViewID(), nil, ""); err != nil {
		s.sessions.Remove(session.ID)
		return resp{}, err
	}
	if !target.Library.Editable {
		s.sessions.Remove(session.ID)
		return jsonResp(500, map[string]any{"libraryEditable": false}), nil
	}
	for i := range items {
		items[i].Collections = collectionKeys(target)
	}
	s.applyTagTypes(items)
	saved, err := s.store.SaveItems(ctx, target.Library.ID, items)
	if err != nil {
		s.sessions.Remove(session.ID)
		return resp{}, err
	}
	for i := range saved {
		session.AddItem(saved[i].Key, saved[i])
	}
	return jsonResp(201, saved), nil
}

func (s *Server) handleInstallStyle(r *request) (resp, error) {
	style := string(r.raw)
	if v, ok := r.json.(string); ok {
		style = v
	}
	name, err := s.styles.InstallStyle(r.context(), style, r.query.Get("origin"))
	if err != nil {
		return text(400, err.Error()), nil
	}
	return jsonResp(201, map[string]string{"name": name}), nil
}

func (s *Server) handleGetClientHostnames(r *request) (resp, error) {
	hostnames, err := s.proxies.Hostnames(r.context())
	if err != nil {
		return resp{}, err
	}
	if hostnames == nil {
		hostnames = []string{}
	}
	return jsonResp(200, hostnames), nil
}

func (s *Server) handleProxies(r *request) (resp, error) {
	proxies, err := s.proxies.Proxies(r.context())
	if err != nil {
		return resp{}, err
	}
	if proxies == nil {
		proxies = []map[string]any{}
	}
	return jsonResp(200, proxies), nil
}

func (s *Server) handleDelaySync(r *request) (resp, error) {
	if s.cfg.Hooks.DelaySync != nil {
		if err := s.cfg.Hooks.DelaySync(r.context(), 10000); err != nil {
			return resp{}, err
		}
	}
	return statusOnly(204), nil
}

func (s *Server) handleSendToBack(r *request) (resp, error) {
	if s.cfg.Hooks.SendToBack != nil {
		if err := s.cfg.Hooks.SendToBack(r.context()); err != nil {
			return resp{}, err
		}
	}
	return statusOnly(200), nil
}

func (s *Server) handleSessionProgress(r *request) (resp, error) {
	if data := jsonMap(r); data != nil {
		if session, ok := s.sessions.Get(jsonString(data, "sessionID")); ok {
			out := map[string]any{}
			for _, key := range session.ConnectorKeys() {
				out[key] = 100
			}
			return jsonResp(200, out), nil
		}
	}
	return jsonResp(200, map[string]any{}), nil
}

func (s *Server) handleIntegrationUnsupported(r *request) (resp, error) {
	return text(501, "Document integration is not implemented\n"), nil
}

func (s *Server) handleMacWordCommand(r *request) (resp, error) {
	if s.cfg.Word == nil {
		return text(501, "Document integration is not implemented\n"), nil
	}
	agent, command := r.query.Get("agent"), r.query.Get("command")
	document, version := fixLatin1UTF8(r.query.Get("document")), r.query.Get("templateVersion")
	go s.cfg.Word(agent, command, document, version)
	return resp{status: 200}, nil
}

func fixLatin1UTF8(s string) string {
	b := make([]byte, 0, len(s))
	for _, r := range s {
		if r > 0xff {
			return s
		}
		b = append(b, byte(r))
	}
	if !utf8.Valid(b) {
		return s
	}
	return string(b)
}

func (r *request) context() context.Context {
	if r.ctx != nil {
		return r.ctx
	}
	return context.Background()
}

func jsonBool(m map[string]any, key string) bool {
	v, _ := m[key].(bool)
	return v
}

func jsonStringSlice(v any) []string {
	switch v := v.(type) {
	case string:
		if v == "" {
			return nil
		}
		parts := strings.Split(v, ",")
		out := make([]string, 0, len(parts))
		for _, p := range parts {
			out = append(out, p)
		}
		return out
	case []any:
		out := make([]string, 0, len(v))
		for _, e := range v {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func collectionKeys(t Target) []string {
	if t.Collection == nil {
		return nil
	}
	return []string{t.Collection.Key}
}
