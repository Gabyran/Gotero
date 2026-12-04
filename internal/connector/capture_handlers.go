package connector

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
	_ "gotero/internal/translate/native/all"
)

type captureAttachmentInput struct {
	Title       string `json:"title,omitempty"`
	URL         string `json:"url,omitempty"`
	ContentType string `json:"contentType,omitempty"`
	Filename    string `json:"filename,omitempty"`
	DataBase64  string `json:"dataBase64,omitempty"`
	Data        string `json:"data,omitempty"`
}

func (s *CaptureServer) handlePairStart(w http.ResponseWriter, r *http.Request) {
	body, err := readCaptureBody(r)
	if err != nil {
		writeCaptureJSON(w, http.StatusBadRequest, map[string]string{"error": "INVALID_BODY"})
		return
	}
	var req struct {
		ClientName string `json:"clientName"`
		Name       string `json:"name"`
		Browser    string `json:"browser"`
	}
	if len(body) > 0 {
		if err := json.Unmarshal(body, &req); err != nil {
			writeCaptureJSON(w, http.StatusBadRequest, map[string]string{"error": "INVALID_JSON"})
			return
		}
	}
	name := strings.TrimSpace(req.ClientName)
	if name == "" {
		name = strings.TrimSpace(req.Name)
	}
	ch, err := s.pairing.StartPairing(name, req.Browser)
	if err != nil {
		writeCaptureJSON(w, http.StatusInternalServerError, map[string]string{"error": "PAIRING_START_FAILED"})
		return
	}
	if s.cfg.Hooks.OnPairingStart != nil {
		s.cfg.Hooks.OnPairingStart(ch)
	}
	expiresIn := int(ch.ExpiresAt.Sub(ch.CreatedAt).Seconds())
	writeCaptureJSON(w, http.StatusCreated, map[string]any{
		"pairID":     ch.PairID,
		"code":       ch.Code,
		"clientName": ch.Name,
		"browser":    ch.Browser,
		"status":     ch.Status,
		"expiresIn":  expiresIn,
		"expiresAt":  ch.ExpiresAt,
	})
}

func (s *CaptureServer) handlePairStatus(w http.ResponseWriter, r *http.Request) {
	pairID := strings.TrimSpace(r.URL.Query().Get("id"))
	if pairID == "" {
		writeCaptureJSON(w, http.StatusBadRequest, map[string]string{"error": "PAIR_ID_REQUIRED"})
		return
	}
	res, err := s.pairing.GetStatus(pairID)
	if err != nil {
		if errors.Is(err, ErrPairingNotFound) {
			writeCaptureJSON(w, http.StatusNotFound, map[string]string{"error": "PAIRING_NOT_FOUND"})
			return
		}
		writeCaptureJSON(w, http.StatusInternalServerError, map[string]string{"error": "PAIRING_STATUS_FAILED"})
		return
	}
	writeCaptureJSON(w, http.StatusOK, res)
}

func (s *CaptureServer) handleCapturePing(w http.ResponseWriter, _ *http.Request, client PairedClient) {
	writeCaptureJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"version":    s.cfg.Version,
		"apiVersion": CaptureAPIVersion,
		"paired":     true,
		"client": map[string]any{
			"id":      client.ID,
			"name":    client.Name,
			"browser": client.Browser,
		},
	})
}

func (s *CaptureServer) handleCaptureTargets(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	selected, err := s.resolveSaveTarget(ctx, "")
	if err != nil {
		writeCaptureJSON(w, http.StatusInternalServerError, map[string]string{"error": "TARGET_UNAVAILABLE"})
		return
	}
	libs, err := s.store.Libraries(ctx)
	if err != nil {
		writeCaptureJSON(w, http.StatusInternalServerError, map[string]string{"error": "STORE_ERROR"})
		return
	}

	targets := make([]map[string]any, 0)
	for _, lib := range libs {
		if !lib.Editable {
			continue
		}
		targets = append(targets, map[string]any{
			"id":            lib.TreeViewID(),
			"libraryID":     lib.ID,
			"name":          lib.Name,
			"type":          "library",
			"level":         0,
			"parentId":      "",
			"path":          []string{lib.Name},
			"filesEditable": lib.FilesEditable,
		})
		colls, err := s.store.Collections(ctx, lib.ID)
		if err != nil {
			writeCaptureJSON(w, http.StatusInternalServerError, map[string]string{"error": "STORE_ERROR"})
			return
		}
		for _, c := range orderCollectionsForTargets(lib, colls) {
			targets = append(targets, map[string]any{
				"id":            c.TreeViewID(),
				"libraryID":     lib.ID,
				"collectionID":  c.ID,
				"collectionKey": c.Key,
				"parentKey":     c.ParentKey,
				"parentId":      c.ParentID,
				"name":          c.Name,
				"type":          "collection",
				"level":         c.Level,
				"path":          c.Path,
				"filesEditable": lib.FilesEditable,
			})
		}
	}

	selInfo := map[string]any{
		"id":            selected.TreeViewID(),
		"libraryID":     selected.Library.ID,
		"libraryName":   selected.Library.Name,
		"name":          selected.Library.Name,
		"filesEditable": selected.Library.FilesEditable,
	}
	if selected.Collection != nil {
		selInfo["collectionID"] = selected.Collection.ID
		selInfo["collectionKey"] = selected.Collection.Key
		selInfo["name"] = selected.Collection.Name
	}

	writeCaptureJSON(w, http.StatusOK, map[string]any{
		"selected": selInfo,
		"targets":  targets,
	})
}

func (s *CaptureServer) handleCapturePage(w http.ResponseWriter, r *http.Request) {
	body, err := readCaptureBody(r)
	if err != nil {
		writeCaptureJSON(w, http.StatusBadRequest, map[string]string{"error": "INVALID_BODY"})
		return
	}
	var req struct {
		URL          string                   `json:"url"`
		HTML         string                   `json:"html"`
		Title        string                   `json:"title"`
		Target       string                   `json:"target"`
		Tags         []string                 `json:"tags"`
		Note         string                   `json:"note"`
		SaveSnapshot bool                     `json:"saveSnapshot"`
		Snapshot     string                   `json:"snapshot"`
		Attachments  []captureAttachmentInput `json:"attachments"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		writeCaptureJSON(w, http.StatusBadRequest, map[string]string{"error": "INVALID_JSON"})
		return
	}
	if strings.TrimSpace(req.URL) == "" && strings.TrimSpace(req.HTML) == "" {
		writeCaptureJSON(w, http.StatusBadRequest, map[string]string{"error": "URL_OR_HTML_REQUIRED"})
		return
	}

	ctx := r.Context()
	target, err := s.resolveSaveTarget(ctx, req.Target)
	if err != nil {
		writeCaptureJSON(w, http.StatusBadRequest, map[string]string{"error": "INVALID_TARGET"})
		return
	}
	if !target.Library.Editable {
		writeCaptureJSON(w, http.StatusForbidden, map[string]any{"error": "LIBRARY_READ_ONLY", "libraryEditable": false})
		return
	}

	var itemData ItemData
	if s.capturer != nil {
		itemData, err = s.capturer.Capture(ctx, req.URL, req.HTML)
		if err != nil {
			writeCaptureJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
			return
		}
	} else {
		itemData = fallbackCaptureHTML(req.URL, req.HTML, req.Title)
	}

	if itemData.ItemType == "" {
		itemData.ItemType = "webpage"
	}
	if itemData.Title == "" {
		itemData.Title = strings.TrimSpace(req.Title)
	}
	if itemData.Title == "" {
		itemData.Title = req.URL
	}
	if itemData.URL == "" {
		itemData.URL = req.URL
	}
	if itemData.AccessDate == "" {
		itemData.AccessDate = nowSQL()
	}

	datas := []ItemData{itemData}
	s.applyCaptureTagTypes(datas)
	datas[0].Collections = collectionKeys(target)
	datas[0].Tags = appendManualTags(datas[0].Tags, req.Tags)

	saved, err := s.store.SaveItems(ctx, target.Library.ID, datas)
	if err != nil {
		writeCaptureJSON(w, http.StatusInternalServerError, map[string]string{"error": "SAVE_FAILED"})
		return
	}
	parent := saved[0]

	if strings.TrimSpace(req.Note) != "" {
		if _, err := s.store.SaveItems(ctx, target.Library.ID, []ItemData{{
			ItemType:   ItemTypeNote,
			ParentItem: parent.Key,
			Note:       req.Note,
		}}); err != nil {
			writeCaptureJSON(w, http.StatusInternalServerError, map[string]string{"error": "SAVE_NOTE_FAILED"})
			return
		}
	}

	attachments := req.Attachments
	if req.Snapshot != "" || (req.SaveSnapshot && s.automaticSnapshots() && req.HTML != "") {
		snapHTML := req.Snapshot
		if snapHTML == "" {
			snapHTML = req.HTML
		}
		attachments = append(attachments, captureAttachmentInput{
			Title:       parent.Data.Title,
			URL:         parent.Data.URL,
			ContentType: "text/html",
			Data:        snapHTML,
		})
	}
	savedAtts, err := s.saveCaptureAttachments(ctx, target, parent, attachments)
	if err != nil {
		writeCaptureJSON(w, http.StatusInternalServerError, map[string]string{"error": "SAVE_ATTACHMENT_FAILED"})
		return
	}

	writeCaptureJSON(w, http.StatusCreated, map[string]any{
		"items":       saved,
		"attachments": savedAtts,
		"target":      target.TreeViewID(),
	})
}

func (s *CaptureServer) handleCaptureImport(w http.ResponseWriter, r *http.Request) {
	body, err := readCaptureBody(r)
	if err != nil {
		writeCaptureJSON(w, http.StatusBadRequest, map[string]string{"error": "INVALID_BODY"})
		return
	}

	var req struct {
		Data        string                   `json:"data"`
		URL         string                   `json:"url"`
		Target      string                   `json:"target"`
		Tags        []string                 `json:"tags"`
		Note        string                   `json:"note"`
		DryRun      bool                     `json:"dryRun"`
		Items       []json.RawMessage        `json:"items"`
		Attachments []captureAttachmentInput `json:"attachments"`
		Snapshot    string                   `json:"snapshot"`
	}

	ct := contentTypeOf(r.Header.Get("Content-Type"))
	if ct == "" || ct == "application/json" {
		if err := json.Unmarshal(body, &req); err != nil {
			// Fall back to treating raw body as text only if not JSON object/array syntax.
			req.Data = string(body)
		}
	} else {
		req.Data = string(body)
	}

	ctx := r.Context()
	var (
		parsed []ItemData
		notes  [][]string
	)

	switch {
	case strings.TrimSpace(req.Data) != "":
		if s.importer == nil {
			writeCaptureJSON(w, http.StatusBadRequest, map[string]string{"error": "NO_IMPORTER"})
			return
		}
		items, err := s.importer.Import(ctx, req.Data)
		if err != nil || len(items) == 0 {
			writeCaptureJSON(w, http.StatusBadRequest, map[string]string{"error": "IMPORT_FAILED"})
			return
		}
		parsed = items
		notes = make([][]string, len(parsed))
	case len(req.Items) > 0:
		var err error
		parsed, notes, _, err = decodeCaptureItems(req.Items)
		if err != nil || len(parsed) == 0 {
			writeCaptureJSON(w, http.StatusBadRequest, map[string]string{"error": "INVALID_ITEMS"})
			return
		}
	default:
		writeCaptureJSON(w, http.StatusBadRequest, map[string]string{"error": "DATA_OR_ITEMS_REQUIRED"})
		return
	}

	if req.URL != "" {
		for i := range parsed {
			if parsed[i].URL == "" {
				parsed[i].URL = req.URL
			}
		}
	}

	if req.DryRun {
		writeCaptureJSON(w, http.StatusOK, map[string]any{
			"items": parsed,
		})
		return
	}

	target, err := s.resolveSaveTarget(ctx, req.Target)
	if err != nil {
		writeCaptureJSON(w, http.StatusBadRequest, map[string]string{"error": "INVALID_TARGET"})
		return
	}
	if !target.Library.Editable {
		writeCaptureJSON(w, http.StatusForbidden, map[string]any{"error": "LIBRARY_READ_ONLY", "libraryEditable": false})
		return
	}

	s.applyCaptureTagTypes(parsed)
	for i := range parsed {
		parsed[i].Collections = collectionKeys(target)
		parsed[i].Tags = appendManualTags(parsed[i].Tags, req.Tags)
		if parsed[i].AccessDate == "" {
			parsed[i].AccessDate = nowSQL()
		}
	}

	saved, err := s.store.SaveItems(ctx, target.Library.ID, parsed)
	if err != nil {
		writeCaptureJSON(w, http.StatusInternalServerError, map[string]string{"error": "SAVE_FAILED"})
		return
	}

	var noteBatch []ItemData
	for i := range saved {
		if i < len(notes) {
			for _, note := range notes[i] {
				if strings.TrimSpace(note) == "" {
					continue
				}
				noteBatch = append(noteBatch, ItemData{
					ItemType:   ItemTypeNote,
					ParentItem: saved[i].Key,
					Note:       note,
				})
			}
		}
	}
	if strings.TrimSpace(req.Note) != "" && len(saved) > 0 {
		noteBatch = append(noteBatch, ItemData{
			ItemType:   ItemTypeNote,
			ParentItem: saved[0].Key,
			Note:       req.Note,
		})
	}
	if len(noteBatch) > 0 {
		_, _ = s.store.SaveItems(ctx, target.Library.ID, noteBatch)
	}

	var savedAtts []Item
	if len(saved) > 0 {
		atts := req.Attachments
		if req.Snapshot != "" {
			atts = append(atts, captureAttachmentInput{
				Title:       saved[0].Data.Title,
				URL:         saved[0].Data.URL,
				ContentType: "text/html",
				Data:        req.Snapshot,
			})
		}
		savedAtts, err = s.saveCaptureAttachments(ctx, target, saved[0], atts)
		if err != nil {
			writeCaptureJSON(w, http.StatusInternalServerError, map[string]string{"error": "SAVE_ATTACHMENT_FAILED"})
			return
		}
	}

	writeCaptureJSON(w, http.StatusCreated, map[string]any{
		"items":       saved,
		"attachments": savedAtts,
		"target":      target.TreeViewID(),
	})
}

func (s *CaptureServer) handleCaptureSave(w http.ResponseWriter, r *http.Request) {
	body, err := readCaptureBody(r)
	if err != nil {
		writeCaptureJSON(w, http.StatusBadRequest, map[string]string{"error": "INVALID_BODY"})
		return
	}
	var req struct {
		Target      string                   `json:"target"`
		Tags        []string                 `json:"tags"`
		Note        string                   `json:"note"`
		Items       []json.RawMessage        `json:"items"`
		Attachments []captureAttachmentInput `json:"attachments"`
		Snapshot    string                   `json:"snapshot"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		writeCaptureJSON(w, http.StatusBadRequest, map[string]string{"error": "INVALID_JSON"})
		return
	}
	if len(req.Items) == 0 {
		writeCaptureJSON(w, http.StatusBadRequest, map[string]string{"error": "ITEMS_REQUIRED"})
		return
	}

	datas, itemNotes, itemAtts, err := decodeCaptureItems(req.Items)
	if err != nil {
		writeCaptureJSON(w, http.StatusBadRequest, map[string]string{"error": "INVALID_ITEMS"})
		return
	}

	ctx := r.Context()
	target, err := s.resolveSaveTarget(ctx, req.Target)
	if err != nil {
		writeCaptureJSON(w, http.StatusBadRequest, map[string]string{"error": "INVALID_TARGET"})
		return
	}
	if !target.Library.Editable {
		writeCaptureJSON(w, http.StatusForbidden, map[string]any{"error": "LIBRARY_READ_ONLY", "libraryEditable": false})
		return
	}

	s.applyCaptureTagTypes(datas)
	for i := range datas {
		datas[i].Collections = collectionKeys(target)
		datas[i].Tags = appendManualTags(datas[i].Tags, req.Tags)
		if datas[i].AccessDate == "" {
			datas[i].AccessDate = nowSQL()
		}
	}

	saved, err := s.store.SaveItems(ctx, target.Library.ID, datas)
	if err != nil {
		writeCaptureJSON(w, http.StatusInternalServerError, map[string]string{"error": "SAVE_FAILED"})
		return
	}

	var noteBatch []ItemData
	var savedAtts []Item
	for i := range saved {
		for _, note := range itemNotes[i] {
			if strings.TrimSpace(note) == "" {
				continue
			}
			noteBatch = append(noteBatch, ItemData{
				ItemType:   ItemTypeNote,
				ParentItem: saved[i].Key,
				Note:       note,
			})
		}
		if strings.TrimSpace(req.Note) != "" {
			noteBatch = append(noteBatch, ItemData{
				ItemType:   ItemTypeNote,
				ParentItem: saved[i].Key,
				Note:       req.Note,
			})
		}
		atts, err := s.saveCaptureAttachments(ctx, target, saved[i], itemAtts[i])
		if err != nil {
			writeCaptureJSON(w, http.StatusInternalServerError, map[string]string{"error": "SAVE_ATTACHMENT_FAILED"})
			return
		}
		savedAtts = append(savedAtts, atts...)
	}
	if len(noteBatch) > 0 {
		if _, err := s.store.SaveItems(ctx, target.Library.ID, noteBatch); err != nil {
			writeCaptureJSON(w, http.StatusInternalServerError, map[string]string{"error": "SAVE_NOTE_FAILED"})
			return
		}
	}

	if len(saved) > 0 {
		topAtts := req.Attachments
		if req.Snapshot != "" {
			topAtts = append(topAtts, captureAttachmentInput{
				Title:       saved[0].Data.Title,
				URL:         saved[0].Data.URL,
				ContentType: "text/html",
				Data:        req.Snapshot,
			})
		}
		atts, err := s.saveCaptureAttachments(ctx, target, saved[0], topAtts)
		if err != nil {
			writeCaptureJSON(w, http.StatusInternalServerError, map[string]string{"error": "SAVE_ATTACHMENT_FAILED"})
			return
		}
		savedAtts = append(savedAtts, atts...)
	}

	writeCaptureJSON(w, http.StatusCreated, map[string]any{
		"items":       saved,
		"attachments": savedAtts,
		"target":      target.TreeViewID(),
	})
}

func (s *CaptureServer) saveCaptureAttachments(ctx context.Context, target Target, parent Item, inputs []captureAttachmentInput) ([]Item, error) {
	if len(inputs) == 0 || !target.Library.FilesEditable {
		return nil, nil
	}
	var out []Item
	for _, in := range inputs {
		ct := normalizeContentType(in.ContentType)
		if ct == "text/html" && !s.automaticSnapshots() {
			continue
		}
		var payload []byte
		switch {
		case in.DataBase64 != "":
			dec, err := base64.StdEncoding.DecodeString(in.DataBase64)
			if err != nil {
				return nil, err
			}
			payload = dec
		case in.Data != "":
			payload = []byte(in.Data)
		default:
			continue
		}
		title := strings.TrimSpace(in.Title)
		if title == "" {
			title = parent.Data.Title
			if title == "" {
				title = "Attachment"
			}
		}
		filename := strings.TrimSpace(in.Filename)
		if filename == "" {
			filename = attachmentFilename(title, in.URL, ct)
		}
		saved, err := s.store.SaveItems(ctx, parent.Library.ID, []ItemData{{
			ItemType:    ItemTypeAttachment,
			ParentItem:  parent.Key,
			Title:       title,
			URL:         in.URL,
			ContentType: ct,
			LinkMode:    "imported_url",
			AccessDate:  nowSQL(),
			Filename:    filename,
		}})
		if err != nil {
			return nil, err
		}
		att := saved[0]
		if err := s.store.SaveFile(ctx, att.Key, File{
			Data:        payload,
			ContentType: ct,
			Filename:    filename,
		}); err != nil {
			return nil, err
		}
		out = append(out, att)
	}
	return out, nil
}

func decodeCaptureItems(rawItems []json.RawMessage) ([]ItemData, [][]string, [][]captureAttachmentInput, error) {
	datas := make([]ItemData, 0, len(rawItems))
	notes := make([][]string, 0, len(rawItems))
	atts := make([][]captureAttachmentInput, 0, len(rawItems))
	for _, raw := range rawItems {
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, nil, nil, err
		}
		var d ItemData
		if err := json.Unmarshal(raw, &d); err != nil {
			return nil, nil, nil, err
		}
		d.Key = ""
		d.Version = 0
		if d.ItemType == "" {
			d.ItemType = "webpage"
		}
		delete(d.Extra, "id")
		delete(d.Extra, "attachments")
		delete(d.Extra, "notes")
		delete(d.Extra, "sessionID")

		var itemNotes []string
		if rawNotes, ok := m["notes"].([]any); ok {
			for _, n := range rawNotes {
				switch nv := n.(type) {
				case string:
					if strings.TrimSpace(nv) != "" {
						itemNotes = append(itemNotes, nv)
					}
				case map[string]any:
					if s, _ := nv["note"].(string); strings.TrimSpace(s) != "" {
						itemNotes = append(itemNotes, s)
					}
				}
			}
		}
		var itemAtts []captureAttachmentInput
		if rawAtts, ok := m["attachments"]; ok {
			if b, err := json.Marshal(rawAtts); err == nil {
				_ = json.Unmarshal(b, &itemAtts)
			}
		}

		datas = append(datas, d)
		notes = append(notes, itemNotes)
		atts = append(atts, itemAtts)
	}
	return datas, notes, atts, nil
}

func appendManualTags(existing []Tag, manual []string) []Tag {
	if len(manual) == 0 {
		return existing
	}
	seen := make(map[string]bool, len(existing))
	for _, t := range existing {
		seen[t.Tag] = true
	}
	for _, m := range manual {
		m = strings.TrimSpace(m)
		if m == "" || seen[m] {
			continue
		}
		seen[m] = true
		existing = append(existing, Tag{Tag: m, Type: 0})
	}
	return existing
}

var htmlTitleTagRe = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)

func fallbackCaptureHTML(pageURL, htmlContent, hintTitle string) ItemData {
	title := strings.TrimSpace(hintTitle)
	if title == "" && htmlContent != "" {
		if m := htmlTitleTagRe.FindStringSubmatch(htmlContent); len(m) > 1 {
			title = strings.TrimSpace(m[1])
		}
	}
	if title == "" {
		title = pageURL
	}
	return ItemData{
		ItemType:   "webpage",
		Title:      title,
		URL:        pageURL,
		AccessDate: nowSQL(),
	}
}

type nativeCaptureImporter struct {
	svc *translate.Service
}

func newNativeCaptureImporter() Importer {
	return &nativeCaptureImporter{
		svc: native.NewService(nil),
	}
}

func (n *nativeCaptureImporter) Import(ctx context.Context, data string) ([]ItemData, error) {
	res, err := n.svc.ImportString(ctx, data, translate.ImportOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]ItemData, 0, len(res.Items))
	for _, item := range res.Items {
		norm := make(map[string]any, len(item))
		for k, v := range item {
			if k == "key" || k == "version" {
				continue
			}
			norm[k] = v
		}
		raw, err := json.Marshal(norm)
		if err != nil {
			return nil, err
		}
		var d ItemData
		if err := json.Unmarshal(raw, &d); err != nil {
			return nil, err
		}
		if d.ItemType == ItemTypeNote || d.ItemType == ItemTypeAttachment {
			continue
		}
		out = append(out, d)
	}
	return out, nil
}
