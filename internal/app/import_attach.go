package app

import (
	"context"
	"errors"
	"io"
	"net/url"
	"os"
	pathpkg "path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"gotero/internal/connector"
	"gotero/internal/translate"
	"gotero/internal/translate/native"
)

const maxAttachBytes = int64(2) << 30

const (
	attachSkipped = iota
	attachFile
	attachLink
	attachMissing
	attachCanceled
)

type importAttachReport struct {
	Files    int
	Links    int
	Missing  []string
	Skipped  []string
	Canceled bool

	RenamedKeys []string
}

func (r importAttachReport) count() int {
	return r.Files + r.Links
}

func (r *importAttachReport) merge(other importAttachReport) {
	r.Files += other.Files
	r.Links += other.Links
	r.Missing = append(r.Missing, other.Missing...)
	r.Skipped = append(r.Skipped, other.Skipped...)
	r.RenamedKeys = append(r.RenamedKeys, other.RenamedKeys...)
	if other.Canceled {
		r.Canceled = true
	}
}

var attachImportHook func(done, total int)

var attachRun struct {
	sync.Mutex
	cancel context.CancelFunc
}

var attachProgress struct {
	sync.Mutex
	done, total int
	running     bool
}

func attachBatchRunning() (int, int, bool) {
	attachProgress.Lock()
	defer attachProgress.Unlock()
	return attachProgress.done, attachProgress.total, attachProgress.running
}

func setAttachProgress(done, total int, running bool) {
	attachProgress.Lock()
	attachProgress.done, attachProgress.total, attachProgress.running = done, total, running
	attachProgress.Unlock()
}

func (a *App) cancelImportAttachments() {
	attachRun.Lock()
	cancel := attachRun.cancel
	attachRun.Unlock()
	if cancel == nil {
		a.setStatus("现在没有在导入附件")
		return
	}
	cancel()
	a.setStatus("正在取消导入附件…")
}

func beginAttachRun() (context.Context, func()) {
	ctx, cancel := context.WithCancel(context.Background())
	attachRun.Lock()
	attachRun.cancel = cancel
	attachRun.Unlock()
	return ctx, func() {
		cancel()
		attachRun.Lock()
		attachRun.cancel = nil
		attachRun.Unlock()
	}
}

var (
	webURLRe    = regexp.MustCompile(`(?i)^(https?|ftp)://`)
	drivePathRe = regexp.MustCompile(`(?i)^[a-z]:[\\/]`)
	uncPathRe   = regexp.MustCompile(`^[\\/]{2}[^\\/]+[\\/]`)
	fileURLRe   = regexp.MustCompile(`^/[A-Za-z]:[\\/]`)
)

func isWindowsAbsPath(path string) bool {
	return drivePathRe.MatchString(path) || uncPathRe.MatchString(path)
}

func (a *App) importAttachments(lib int, atts []translate.Attachment, baseDir string) importAttachReport {
	var rep importAttachReport
	if len(atts) == 0 {
		return rep
	}
	ctx, stop := beginAttachRun()
	defer stop()
	setAttachProgress(0, len(atts), true)
	defer setAttachProgress(0, 0, false)
	for i, att := range atts {
		if ctx.Err() != nil {
			rep.Canceled = true
			return rep
		}
		if attachImportHook != nil {
			attachImportHook(i, len(atts))
		}
		setAttachProgress(i, len(atts), true)
		if i == 0 || (i+1)%20 == 0 || i+1 == len(atts) {
			a.setStatus("正在导入附件 " + itoa(i+1) + "/" + itoa(len(atts)) + "…")
		}
		kind, detail := a.importOneAttachment(ctx, lib, att, baseDir)
		switch kind {
		case attachFile:
			rep.Files++
		case attachLink:
			rep.Links++
		case attachMissing:
			rep.Missing = append(rep.Missing, detail)
		case attachCanceled:
			rep.Canceled = true
			return rep
		default:
			if detail != "" {
				rep.Skipped = append(rep.Skipped, detail)
			}
		}
	}
	return rep
}

func (a *App) importOneAttachment(ctx context.Context, lib int, att translate.Attachment, baseDir string) (int, string) {
	local, link := attachmentTarget(att, baseDir)
	if link != "" {
		title := strings.TrimSpace(att.Title)
		if title == "" {
			title = link
		}
		data := connector.ItemData{ItemType: "attachment", ParentItem: att.ParentKey, Title: title, URL: link, ContentType: att.MimeType, LinkMode: "linked_url"}
		if _, err := a.st.SaveItems(ctx, lib, []connector.ItemData{data}); err != nil {
			if errors.Is(err, context.Canceled) {
				return attachCanceled, ""
			}
			return attachSkipped, link + "（链接写入失败：" + err.Error() + "）"
		}
		return attachLink, ""
	}
	if local == "" {
		return attachSkipped, strings.TrimSpace(att.Path) + "（相对路径，找不到导入文件所在目录）"
	}
	info, err := os.Lstat(local)
	if err != nil {
		return attachMissing, local
	}
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		return attachSkipped, local + "（符号链接）"
	case info.IsDir():
		return attachSkipped, local + "（文件夹）"
	case !info.Mode().IsRegular():
		return attachSkipped, local + "（不是普通文件）"
	case info.Size() > maxAttachBytes:
		return attachSkipped, local + "（超过 2GB）"
	}
	key := native.NewKey()
	name := filepath.Base(local)
	dst := a.st.StoragePath(key, name)
	if err := copyAttachmentFile(ctx, local, dst); err != nil {
		if errors.Is(err, context.Canceled) {
			return attachCanceled, ""
		}
		return attachSkipped, local + "（拷贝失败：" + err.Error() + "）"
	}
	ct := contentTypeOf(local)
	if (ct == "" || ct == "application/octet-stream") && att.MimeType != "" {
		ct = att.MimeType
	}
	data := connector.ItemData{
		Key: key, ItemType: "attachment", ParentItem: att.ParentKey,
		Title: attachmentTitle(att, ct, name), ContentType: ct,
		LinkMode: "imported_file", Filename: name,
	}
	if _, err := a.st.SaveItems(ctx, lib, []connector.ItemData{data}); err != nil {
		os.Remove(dst)
		if errors.Is(err, context.Canceled) {
			return attachCanceled, ""
		}
		return attachSkipped, local + "（写入失败：" + err.Error() + "）"
	}
	return attachFile, ""
}

func attachmentTarget(att translate.Attachment, baseDir string) (string, string) {
	raw := strings.TrimSpace(att.Path)
	if raw != "" {
		if path, ok := fileURLPath(raw); ok {
			return absoluteAttachmentPath(path), ""
		}
		if webURLRe.MatchString(raw) {
			return "", raw
		}
		if !filepath.IsAbs(raw) && !isWindowsAbsPath(raw) {
			if baseDir == "" {
				return "", ""
			}
			raw = filepath.Join(baseDir, raw)
		}
		local := absoluteAttachmentPath(raw)
		if _, err := os.Lstat(local); err != nil {
			if alt, ok := endnoteBundlePath(local); ok {
				return alt, ""
			}
		}
		return local, ""
	}
	if u := strings.TrimSpace(att.URL); u != "" {
		return "", u
	}
	return "", ""
}

func absoluteAttachmentPath(path string) string {
	if isWindowsAbsPath(path) {
		return path
	}
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return path
}

func endnoteBundleParts(path string) (string, string, bool) {
	const marker = ".Data/PDF/"
	slashed := strings.ReplaceAll(path, "\\", "/")
	i := strings.LastIndex(slashed, marker)
	if i < 0 {
		return "", "", false
	}
	tail := slashed[i+len(marker):]
	if tail == "" {
		return "", "", false
	}
	base := pathpkg.Dir(slashed[:i])
	if base == "" || base == "." {
		return "", "", false
	}
	return base, tail, true
}

func endnoteBundlePath(path string) (string, bool) {
	base, tail, ok := endnoteBundleParts(path)
	if !ok {
		return "", false
	}
	for _, dir := range []string{"files", "PDF"} {
		candidate := filepath.Join(filepath.FromSlash(base), dir, filepath.FromSlash(tail))
		if _, err := os.Lstat(candidate); err == nil {
			return candidate, true
		}
	}
	return "", false
}

func fileURLPath(raw string) (string, bool) {
	if !strings.HasPrefix(strings.ToLower(raw), "file:") {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", false
	}
	path := u.Path
	if u.Host != "" && u.Host != "localhost" {
		path = "//" + u.Host + path
	}
	if path == "" {
		path = u.Opaque
	}
	if path == "" {
		return "", false
	}
	if decoded, err := url.PathUnescape(path); err == nil {
		path = decoded
	}
	if fileURLRe.MatchString(path) {
		path = path[1:]
	}
	return path, true
}

func attachmentTitle(att translate.Attachment, contentType, filename string) string {
	if title := strings.TrimSpace(att.Title); title != "" {
		return title
	}
	switch contentType {
	case "application/pdf":
		return "PDF"
	case "application/caj":
		return "CAJ"
	case "text/html", "application/xhtml+xml":
		return "网页快照"
	case "application/epub+zip":
		return "EPUB"
	}
	return filename
}

func copyAttachmentFile(ctx context.Context, src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".part"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	buf := make([]byte, 32*1024)
	var copied error
	for {
		if err := ctx.Err(); err != nil {
			copied = err
			break
		}
		n, rerr := in.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				copied = werr
				break
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			copied = rerr
			break
		}
	}
	if copied == nil {
		copied = out.Close()
		if copied == nil {
			copied = os.Rename(tmp, dst)
		}
	}
	if copied != nil {
		out.Close()
		os.Remove(tmp)
		return copied
	}
	return nil
}

func attachmentListText(list []string, limit int) string {
	if len(list) == 0 {
		return ""
	}
	shown := list
	if limit > 0 && len(shown) > limit {
		shown = shown[:limit]
	}
	text := strings.Join(shown, "、")
	if len(list) > len(shown) {
		text += " 等 " + itoa(len(list)) + " 个"
	}
	return text
}

func (a *App) logAttachmentProblems(rep importAttachReport) {
	for _, path := range rep.Missing {
		a.logf("附件文件没找到：%s", path)
	}
	for _, path := range rep.Skipped {
		a.logf("附件跳过：%s", path)
	}
}

func attachSummary(rep importAttachReport) string {
	msg := ""
	if n := rep.count(); n > 0 {
		msg += "，带进来 " + itoa(n) + " 个附件"
	}
	if len(rep.Missing) > 0 {
		msg += "；" + itoa(len(rep.Missing)) + " 个附件的文件没找到：" + attachmentListText(rep.Missing, 3)
	}
	if len(rep.Skipped) > 0 {
		msg += "；" + itoa(len(rep.Skipped)) + " 个附件跳过：" + attachmentListText(rep.Skipped, 3)
	}
	if len(rep.RenamedKeys) > 0 {
		msg += "；" + itoa(len(rep.RenamedKeys)) + " 个引用键重复，已改名：" + attachmentListText(rep.RenamedKeys, 3)
	}
	if rep.Canceled {
		msg += "；附件导入已取消，已导入的条目和附件都保留"
	}
	return msg
}
