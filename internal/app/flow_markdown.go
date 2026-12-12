package app

import (
	"image"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/flowdoc"
	"gotero/internal/mdhtml"
)

func (r *flowReader) loadMarkdown(rc io.ReadSeekCloser) error {
	data, err := io.ReadAll(rc)
	rc.Close()
	if err != nil {
		return err
	}
	r.baseDir = filepath.Dir(r.opts.Path)
	if r.opts.Path == "" {
		r.baseDir = ""
	}
	res := mdhtml.Parse(data, mdhtml.Options{ResolveImage: r.resolveMarkdownImage})
	tree := res.Root
	parsed, perr := flowdoc.Parse(tree, flowdoc.Options{})
	if perr != nil {
		r.setFailure("这个 Markdown 读不出来", perr.Error(), false)
		return nil
	}
	ensureImageBlocks(parsed)
	if len(parsed.Blocks) == 0 {
		r.setFailure("没有找到正文", "这个文件里没有可以显示的文字。", false)
		return nil
	}
	title := strings.TrimSpace(res.Title)
	if title == "" {
		parsed.Title = ""
	}
	ch := &flowChapter{index: 0, title: title, doc: parsed, node: tree, body: flowBody(tree)}
	r.docsMu.Lock()
	r.snap = ch
	r.docs[0] = ch
	r.docsMu.Unlock()
	r.cur = 0
	r.res = r.readMarkdownResource
	r.buildSnapshotTOC(parsed)
	r.recordFileInfo()
	return nil
}

func (r *flowReader) resolveMarkdownImage(src string) (string, int, int, bool) {
	name, full, ok := r.markdownLocalPath(src)
	if !ok {
		return "", 0, 0, false
	}
	_ = name
	info, err := os.Stat(full)
	if err != nil || !info.Mode().IsRegular() {
		return "", 0, 0, false
	}
	w, h := imageConfigOf(full)
	return full, w, h, true
}

func imageConfigOf(path string) (int, int) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return 0, 0
	}
	return cfg.Width, cfg.Height
}

func (r *flowReader) markdownLocalPath(src string) (string, string, bool) {
	src = strings.TrimSpace(src)
	if src == "" || r.baseDir == "" {
		return "", "", false
	}
	low := strings.ToLower(src)
	for _, p := range []string{"http://", "https://", "data:", "mailto:", "//", "/"} {
		if strings.HasPrefix(low, p) {
			return "", "", false
		}
	}
	clean := filepath.Clean(filepath.Join(r.baseDir, filepath.FromSlash(src)))
	rel, err := filepath.Rel(r.baseDir, clean)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", "", false
	}
	return rel, clean, true
}

func (r *flowReader) readMarkdownResource(src string) ([]byte, error) {
	_, full, ok := r.markdownLocalPath(src)
	if !ok {
		return nil, os.ErrNotExist
	}
	info, err := os.Stat(full)
	if err != nil || !info.Mode().IsRegular() {
		return nil, os.ErrNotExist
	}
	return os.ReadFile(full)
}

func (r *flowReader) openMarkdownLink(href string) bool {
	if r.kind != flowMarkdown {
		return false
	}
	raw := strings.TrimSpace(href)
	if raw == "" || strings.HasPrefix(raw, "#") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	if u.Scheme != "" && u.Scheme != "file" {
		return false
	}
	p := u.Path
	if p == "" {
		p = raw
	}
	low := strings.ToLower(p)
	if strings.HasSuffix(low, ".md") || strings.HasSuffix(low, ".markdown") {
		if r.opts.SiblingAttachment != nil {
			if key, ok := r.opts.SiblingAttachment(filepath.Base(p)); ok {
				if r.opts.OpenAttachment != nil {
					r.opts.OpenAttachment(key)
					return true
				}
			}
		}
	}
	if _, full, ok := r.markdownLocalPath(p); ok {
		if info, err := os.Stat(full); err == nil && info.Mode().IsRegular() {
			if r.opts.OpenFile != nil {
				r.opts.OpenFile(full)
				return true
			}
		}
	}
	return false
}

func (r *flowReader) recordFileInfo() {
	if r.opts.Path == "" {
		return
	}
	if info, err := os.Stat(r.opts.Path); err == nil {
		r.fileMod = info.ModTime()
		r.fileSize = info.Size()
	}
	r.statAt = time.Now()
}

func (r *flowReader) maybeReload() {
	if !r.kind.reloadable() || r.opts.Path == "" {
		return
	}
	now := time.Now()
	if now.Sub(r.statAt) < time.Second {
		return
	}
	r.statAt = now
	info, err := os.Stat(r.opts.Path)
	if err != nil || !info.Mode().IsRegular() {
		return
	}
	if info.ModTime().Equal(r.fileMod) && info.Size() == r.fileSize {
		return
	}
	r.reloadFile()
}

func (r *flowReader) reloadFile() {
	r.statAt = time.Now()
	pos := r.currentPos()
	if r.closer != nil {
		r.closer.Close()
		r.closer = nil
	}
	r.searchMu.Lock()
	r.searchGen++
	r.searching = false
	r.hits = nil
	r.hitIdx = 0
	r.searchMu.Unlock()
	r.res = nil
	r.docsMu.Lock()
	r.snap = nil
	r.docs = map[int]*flowChapter{}
	r.docsMu.Unlock()
	r.toc = nil
	r.cur = 0
	r.failure = nil
	r.encrypted = false
	r.fallbackAll = false
	r.layout = nil
	r.measuring = nil
	r.rowRects = map[int]ui.Rect{}
	r.rowEls = map[int]ui.Element{}
	r.paraIDs = map[uint64]int{}
	r.paraKeyByID = map[uint64]flowParaKey{}
	r.paraMaps = map[int][]int{}
	r.paraRects = map[int]ui.Rect{}
	r.selRanges = map[flowParaKey][2]int{}
	r.frameSel = map[flowParaKey][2]int{}
	r.frameCaret = map[flowParaKey]int{}
	r.frameParas = map[flowParaKey]ui.Element{}
	r.frameParaRects = map[flowParaKey]ui.Rect{}
	r.paraText = map[int]string{}
	r.searchCache = map[flowSearchKey]map[int][]flowHit{}
	r.marksDirty = true
	r.imgsMu.Lock()
	r.imgs = map[string]*flowImage{}
	r.imageBytes = 0
	r.imgsMu.Unlock()
	if err := r.loadDocument(); err != nil {
		return
	}
	blocks := len(r.blocks())
	if blocks == 0 {
		return
	}
	if pos.Block >= blocks {
		pos = flowPos{Chapter: 0, Block: blocks - 1}
	}
	r.jump = &pos
	r.status = "文件在外部有改动，已经重新载入"
	r.postUI(func() {
		r.setStatus("文件在外部有改动，已经重新载入")
		bumpRev(r.sig().bodyRev)
		bumpRev(r.sig().docRev)
	})
	if r.opts.Wake != nil {
		r.opts.Wake()
	}
}

func (a *App) attachmentLocalPath(attID int64) string {
	if a.st == nil || attID == 0 {
		return ""
	}
	path, err := a.st.AttachmentLocalPath(attID)
	if err != nil {
		return ""
	}
	return path
}

func (a *App) openLocalFile(path string) {
	if path == "" {
		return
	}
	open := mygo.Shell.OpenPath
	if a.openPath != nil {
		open = a.openPath
	}
	if err := open(path); err != nil {
		a.setStatus(err.Error())
	}
}

func (a *App) openAttachmentByKey(key string) {
	if a.st == nil || key == "" {
		return
	}
	rows, err := a.st.Query(`SELECT id FROM items WHERE key=? AND type='attachment' AND deleted=0`, key)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	var id int64
	if rows.Next() {
		id = rows.Int("id")
	}
	if id == 0 {
		a.setStatus("找不到这个附件")
		return
	}
	a.openTab(id)
}

func (a *App) siblingAttachmentFor(parentKey, name string) (string, bool) {
	if a.st == nil || parentKey == "" || name == "" {
		return "", false
	}
	rows, err := a.st.Query(`SELECT i.key AS k, ifnull(at.path,'') AS p FROM items i
		JOIN attachments at ON at.item=i.id
		WHERE i.parent=(SELECT parent FROM items WHERE key=?) AND i.deleted=0`, parentKey)
	if err != nil {
		return "", false
	}
	for rows.Next() {
		base := attachmentBaseOf(rows.Str("p"))
		if base != "" && strings.EqualFold(base, name) {
			return rows.Str("k"), true
		}
	}
	return "", false
}

func attachmentBaseOf(path string) string {
	if path == "" {
		return ""
	}
	if strings.HasPrefix(path, "storage:") {
		return strings.TrimPrefix(path, "storage:")
	}
	return filepath.Base(path)
}
