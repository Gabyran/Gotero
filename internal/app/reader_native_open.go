//go:build mygo_v0_pending

package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"gotero/internal/caj"
	"gotero/internal/pdf/pdfengine"
	"gotero/internal/pdfapi"
)

type cajFlight struct {
	done      chan struct{}
	cachePath string
	pdfBytes  []byte
	err       error
}

type cajConvertCache struct {
	mu      sync.Mutex
	flights map[string]*cajFlight
}

func (a *App) nativeEngine() pdfapi.Engine {
	return pdfengine.Engine{}
}

func (a *App) cajCachePath(hash string) string {
	if a.dir == "" || hash == "" {
		return ""
	}
	return filepath.Join(a.dir, "cache", "caj-pdf", hash+".pdf")
}

func writeFileAtomicUnique(dst string, data []byte) error {
	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "caj-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func (a *App) openCachedPDFFile(ctx context.Context, cachePath string) (pdfapi.Document, func(), bool) {
	if cachePath == "" {
		return nil, nil, false
	}
	f, err := os.Open(cachePath)
	if err != nil {
		return nil, nil, false
	}
	st, serr := f.Stat()
	if serr != nil || st.Size() <= 0 {
		f.Close()
		return nil, nil, false
	}
	doc, oerr := a.nativeEngine().Open(ctx, f, st.Size())
	if oerr != nil {
		f.Close()
		return nil, nil, false
	}
	return doc, func() { f.Close() }, true
}

func (a *App) openConvertedCAJ(ctx context.Context, raw []byte) (pdfapi.Document, func(), error) {
	sum := sha256.Sum256(raw)
	hash := hex.EncodeToString(sum[:])
	cachePath := a.cajCachePath(hash)

	if doc, dispose, ok := a.openCachedPDFFile(ctx, cachePath); ok {
		return doc, dispose, nil
	}

	// Deduplicate concurrent conversions for the same CAJ content (e.g. thumbnail + preview + tab).
	a.cajCache.mu.Lock()
	if a.cajCache.flights == nil {
		a.cajCache.flights = make(map[string]*cajFlight)
	}
	if fl, active := a.cajCache.flights[hash]; active {
		a.cajCache.mu.Unlock()
		select {
		case <-fl.done:
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		}
		if fl.err != nil {
			return nil, nil, fl.err
		}
		if doc, dispose, ok := a.openCachedPDFFile(ctx, fl.cachePath); ok {
			return doc, dispose, nil
		}
		doc, err := a.nativeEngine().Open(ctx, bytes.NewReader(fl.pdfBytes), int64(len(fl.pdfBytes)))
		if err != nil {
			return nil, nil, err
		}
		return doc, nil, nil
	}

	fl := &cajFlight{done: make(chan struct{})}
	a.cajCache.flights[hash] = fl
	a.cajCache.mu.Unlock()

	defer func() {
		a.cajCache.mu.Lock()
		delete(a.cajCache.flights, hash)
		a.cajCache.mu.Unlock()
		close(fl.done)
	}()

	pdfBytes, err := caj.ConvertToPDF(ctx, raw)
	if err != nil {
		fl.err = err
		return nil, nil, err
	}

	if cachePath != "" {
		if werr := writeFileAtomicUnique(cachePath, pdfBytes); werr == nil {
			fl.cachePath = cachePath
			if doc, dispose, ok := a.openCachedPDFFile(ctx, cachePath); ok {
				return doc, dispose, nil
			}
		}
	}

	fl.pdfBytes = pdfBytes
	doc, err := a.nativeEngine().Open(ctx, bytes.NewReader(pdfBytes), int64(len(pdfBytes)))
	if err != nil {
		fl.err = err
		return nil, nil, err
	}
	return doc, nil, nil
}

func (a *App) openNativeDocument(key string) (pdfapi.Document, func(), error) {
	ctx := context.Background()
	rc, err := a.st.OpenAttachment(ctx, key)
	if err != nil {
		return nil, nil, err
	}

	var head [16]byte
	n, _ := io.ReadFull(rc, head[:])
	isCAJ := n >= 4 && caj.IsCAJData(head[:n])
	if isCAJ {
		rest, rerr := io.ReadAll(rc)
		rc.Close()
		if rerr != nil {
			return nil, nil, rerr
		}
		raw := make([]byte, n+len(rest))
		copy(raw, head[:n])
		copy(raw[n:], rest)
		return a.openConvertedCAJ(ctx, raw)
	}

	if ra, ok := rc.(io.ReaderAt); ok {
		if size, err := rc.Seek(0, io.SeekEnd); err == nil {
			doc, err := a.nativeEngine().Open(ctx, ra, size)
			if err != nil {
				rc.Close()
				return nil, nil, err
			}
			return doc, func() { rc.Close() }, nil
		}
	}

	rest, err := io.ReadAll(rc)
	rc.Close()
	if err != nil {
		return nil, nil, err
	}
	data := make([]byte, n+len(rest))
	copy(data, head[:n])
	copy(data[n:], rest)
	doc, err := a.nativeEngine().Open(ctx, bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, nil, err
	}
	return doc, nil, nil
}

func (a *App) readerAuthor() string {
	if v := strings.TrimSpace(a.st.Pref("reader.author", "")); v != "" {
		return v
	}
	if h, err := os.Hostname(); err == nil && h != "" {
		return h
	}
	return "gotero"
}

func (a *App) openNativeReader(attID int64) {
	a.openTab(attID)
}

func (a *App) openNativeReaderFind(attID int64, find string) {
	a.openTabFind(attID, find)
}
