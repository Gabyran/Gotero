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

	"gotero/internal/caj"
	"gotero/internal/pdf/pdfengine"
	"gotero/internal/pdfapi"
)

func (a *App) nativeEngine() pdfapi.Engine {
	return pdfengine.Engine{}
}

func (a *App) cajCachePath(raw []byte) string {
	if a.dir == "" {
		return ""
	}
	sum := sha256.Sum256(raw)
	return filepath.Join(a.dir, "cache", "caj-pdf", hex.EncodeToString(sum[:])+".pdf")
}

func (a *App) openConvertedCAJ(ctx context.Context, raw []byte) (pdfapi.Document, func(), error) {
	cachePath := a.cajCachePath(raw)
	if cachePath != "" {
		if f, err := os.Open(cachePath); err == nil {
			if st, serr := f.Stat(); serr == nil && st.Size() > 0 {
				if doc, oerr := a.nativeEngine().Open(ctx, f, st.Size()); oerr == nil {
					return doc, func() { f.Close() }, nil
				}
			}
			f.Close()
		}
	}

	pdfBytes, err := caj.ConvertToPDF(ctx, raw)
	if err != nil {
		return nil, nil, err
	}

	if cachePath != "" {
		if err := os.MkdirAll(filepath.Dir(cachePath), 0o755); err == nil {
			tmp := cachePath + ".tmp"
			if werr := os.WriteFile(tmp, pdfBytes, 0o600); werr == nil {
				if rerr := os.Rename(tmp, cachePath); rerr == nil {
					if f, oerr := os.Open(cachePath); oerr == nil {
						if doc, derr := a.nativeEngine().Open(ctx, f, int64(len(pdfBytes))); derr == nil {
							return doc, func() { f.Close() }, nil
						}
						f.Close()
					}
				} else {
					_ = os.Remove(tmp)
				}
			}
		}
	}

	doc, err := a.nativeEngine().Open(ctx, bytes.NewReader(pdfBytes), int64(len(pdfBytes)))
	if err != nil {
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
