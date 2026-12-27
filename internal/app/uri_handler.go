package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"gotero/internal/nreader"
	"gotero/internal/uri"
)

func (a *App) HandleURI(raw string) error {
	if a != nil && !a.isLiveWindow() {
		if act := a.activeApp(); act != nil && act != a {
			return act.HandleURI(raw)
		}
	}
	act, err := uri.Parse(raw)
	if err != nil {
		return err
	}
	if a == nil || a.st == nil {
		return errors.New("uri: store not initialized")
	}

	switch act.Kind {
	case uri.SelectItem:
		id, err := a.resolveURIItemID(act.GroupID, act.Key)
		if err != nil {
			return err
		}
		a.showItemInLibrary(id)
		return nil

	case uri.SelectCollection:
		collID, err := a.resolveURICollectionID(act.GroupID, act.Key)
		if err != nil {
			return err
		}
		if a.tabs().cur != nil || a.tabs().noHome {
			a.selectTab(nil)
		}
		a.goNav(fmt.Sprintf("coll:%d", collID))
		return nil

	case uri.OpenPDF:
		attID, err := a.resolveURIPDFAttachment(act.GroupID, act.Key, act.AnnotationKey)
		if err != nil {
			return err
		}
		if err := a.openURIPDF(attID, act.Page, act.AnnotationKey); err != nil {
			return err
		}
		return nil

	default:
		return fmt.Errorf("uri: unsupported action %q", act.Kind)
	}
}

func (a *App) openURIPDF(attID int64, page int, annotKey string) error {
	if h := a.fileHandler(prefPDFHandler); h != "" {
		a.openAttachmentWithHandler(attID, h)
		return nil
	}
	if a.openNative != nil {
		a.openNative(attID)
	} else {
		a.openTabFind(attID, "")
	}
	owner, tab := a.findAttachmentTab(attID)
	if owner == nil || tab == nil || tab.att != attID {
		if msg := strings.TrimSpace(a.sig().status.Peek()); msg != "" {
			return errors.New(msg)
		}
		return fmt.Errorf("uri: failed to open PDF attachment %d", attID)
	}

	r := tab.r
	if r == nil {
		return nil
	}

	targetPage := -1
	if page >= 1 {
		targetPage = page - 1
	}
	if annotKey != "" {
		if ann, ok := findReaderAnnotation(r, annotKey); ok {
			r.focusAnnot(ann.Key)
			r.revealAnnotCard(ann.Key, true)
			if targetPage < 0 && ann.Page >= 0 {
				targetPage = ann.Page
			}
		}
	}
	if targetPage >= 0 && r.pages > 0 {
		targetPage = clampInt(targetPage, 0, r.pages-1)
		if r.layout != nil {
			r.pending = nil
			r.jumpToRecorded(targetPage)
		} else if r.pending == nil {
			r.pending = &pendingView{page: targetPage, mode: r.scaleMode()}
		} else {
			r.pending.page = targetPage
			r.pending.top = nil
			r.pending.left = nil
		}
	}
	r.wp3bBump()
	owner.bumpTabs()
	return nil
}

func findReaderAnnotation(r *nativeReader, key string) (nreader.Annotation, bool) {
	if r == nil || key == "" {
		return nreader.Annotation{}, false
	}
	for _, ann := range r.annots {
		if ann.Key == key {
			return ann, true
		}
	}
	return r.annotationByKey(r.cardKey(key))
}

func (a *App) resolveURIItemID(groupID, key string) (int64, error) {
	if groupID != "" {
		gid, err := strconv.ParseInt(groupID, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("uri: invalid group %q", groupID)
		}
		r, err := a.st.Query(`SELECT i.id FROM items i JOIN libraries l ON l.id=i.library WHERE l.id=? AND l.type='group' AND i.key=? AND i.deleted=0 LIMIT 1`, gid, key)
		if err != nil {
			return 0, err
		}
		if r.Next() {
			return r.Int("id"), nil
		}
		return 0, fmt.Errorf("uri: item %q not found in group %s", key, groupID)
	}

	libID, _ := a.readerDefaultLibrary()
	r, err := a.st.Query(`SELECT id FROM items WHERE library=? AND key=? AND deleted=0 LIMIT 1`, libID, key)
	if err != nil {
		return 0, err
	}
	if r.Next() {
		return r.Int("id"), nil
	}
	r, err = a.st.Query(`SELECT id FROM items WHERE key=? AND deleted=0 ORDER BY library LIMIT 1`, key)
	if err != nil {
		return 0, err
	}
	if r.Next() {
		return r.Int("id"), nil
	}
	return 0, fmt.Errorf("uri: item %q not found", key)
}

func (a *App) resolveURICollectionID(groupID, key string) (int64, error) {
	if groupID != "" {
		gid, err := strconv.ParseInt(groupID, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("uri: invalid group %q", groupID)
		}
		r, err := a.st.Query(`SELECT c.id FROM collections c JOIN libraries l ON l.id=c.library WHERE l.id=? AND l.type='group' AND c.key=? LIMIT 1`, gid, key)
		if err != nil {
			return 0, err
		}
		if r.Next() {
			return r.Int("id"), nil
		}
		return 0, fmt.Errorf("uri: collection %q not found in group %s", key, groupID)
	}

	libID, _ := a.readerDefaultLibrary()
	r, err := a.st.Query(`SELECT id FROM collections WHERE library=? AND key=? LIMIT 1`, libID, key)
	if err != nil {
		return 0, err
	}
	if r.Next() {
		return r.Int("id"), nil
	}
	r, err = a.st.Query(`SELECT id FROM collections WHERE key=? ORDER BY library LIMIT 1`, key)
	if err != nil {
		return 0, err
	}
	if r.Next() {
		return r.Int("id"), nil
	}
	return 0, fmt.Errorf("uri: collection %q not found", key)
}

func (a *App) resolveURIPDFAttachment(groupID, key, annotKey string) (int64, error) {
	itemID, err := a.resolveURIItemID(groupID, key)
	if err != nil {
		return 0, err
	}
	r, err := a.st.Query(`SELECT type FROM items WHERE id=? AND deleted=0`, itemID)
	if err != nil {
		return 0, err
	}
	itemType := ""
	if r.Next() {
		itemType = r.Str("type")
	}
	if itemType == "attachment" {
		path, ct, err := a.st.AttachmentPath(itemID)
		if err != nil {
			return 0, err
		}
		if !isPDFAttachment(ct, path) {
			return 0, fmt.Errorf("uri: attachment %q is not a PDF", key)
		}
		return itemID, nil
	}

	if annotKey != "" {
		ar, err := a.st.Query(`SELECT a.parent FROM annotations a JOIN items ai ON ai.id=a.item JOIN items pi ON pi.id=a.parent WHERE ai.key=? AND ai.deleted=0 AND pi.parent=? AND pi.deleted=0 LIMIT 1`, annotKey, itemID)
		if err == nil && ar.Next() {
			attID := ar.Int("parent")
			if path, ct, perr := a.st.AttachmentPath(attID); perr == nil && isPDFAttachment(ct, path) {
				return attID, nil
			}
		}
	}

	attID, err := a.st.FirstAttachment(itemID)
	if err != nil {
		return 0, err
	}
	if attID == 0 {
		return 0, fmt.Errorf("uri: item %q has no PDF attachment", key)
	}
	path, ct, err := a.st.AttachmentPath(attID)
	if err != nil {
		return 0, err
	}
	if !isPDFAttachment(ct, path) {
		return 0, fmt.Errorf("uri: item %q has no PDF attachment", key)
	}
	return attID, nil
}

func isPDFAttachment(ct, path string) bool {
	return strings.EqualFold(ct, "application/pdf") || strings.EqualFold(filepath.Ext(path), ".pdf")
}

type uriQueueState struct {
	mu      sync.Mutex
	ready   bool
	pending []string
}

var (
	uriQueuesMu sync.Mutex
	uriQueues   = map[*App]*uriQueueState{}
)

func (a *App) uriQueue() *uriQueueState {
	h := a.hostApp()
	uriQueuesMu.Lock()
	defer uriQueuesMu.Unlock()
	st := uriQueues[h]
	if st == nil {
		st = &uriQueueState{}
		uriQueues[h] = st
	}
	return st
}

func (a *App) onOpenURL(raw string) {
	if a == nil || strings.TrimSpace(raw) == "" {
		return
	}
	st := a.uriQueue()
	st.mu.Lock()
	ready := st.ready || a.windowPtr() != nil || (a.activeApp() != nil && a.activeApp().windowPtr() != nil)
	if !ready {
		st.pending = append(st.pending, raw)
		st.mu.Unlock()
		return
	}
	st.mu.Unlock()
	a.dispatchOpenURL(raw)
}

func (a *App) queueInitialZoteroArgs() {
	if a == nil {
		return
	}
	for _, arg := range os.Args[1:] {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(arg)), "zotero://") {
			a.onOpenURL(arg)
		}
	}
}

func (a *App) flushPendingURLs() {
	if a == nil {
		return
	}
	st := a.uriQueue()
	st.mu.Lock()
	st.ready = true
	pending := st.pending
	st.pending = nil
	st.mu.Unlock()
	for _, raw := range pending {
		a.dispatchOpenURL(raw)
	}
}

func (a *App) dispatchOpenURL(raw string) {
	if a == nil {
		return
	}
	target := a.activeApp()
	if target == nil {
		target = a
	}
	run := func() {
		if err := target.HandleURI(raw); err != nil {
			target.setStatus(err.Error())
			if target.windowPtr() == nil {
				target.sig().status.Set(err.Error())
			}
		}
		target.focusMainWindow()
	}
	if w := target.windowPtr(); w != nil {
		w.Update(run)
		return
	}
	run()
}

