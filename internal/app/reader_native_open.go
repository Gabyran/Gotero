package app

import (
	"bytes"
	"context"
	"io"
	"os"
	"strings"

	"gotero/internal/pdf/pdfengine"
	"gotero/internal/pdfapi"
)

func (a *App) nativeEngine() pdfapi.Engine {
	return pdfengine.Engine{}
}

func (a *App) openNativeDocument(key string) (pdfapi.Document, func(), error) {
	rc, err := a.st.OpenAttachment(context.Background(), key)
	if err != nil {
		return nil, nil, err
	}
	if ra, ok := rc.(io.ReaderAt); ok {
		if size, err := rc.Seek(0, io.SeekEnd); err == nil {
			doc, err := a.nativeEngine().Open(context.Background(), ra, size)
			if err != nil {
				rc.Close()
				return nil, nil, err
			}
			return doc, func() { rc.Close() }, nil
		}
	}
	data, err := io.ReadAll(rc)
	rc.Close()
	if err != nil {
		return nil, nil, err
	}
	doc, err := a.nativeEngine().Open(context.Background(), bytes.NewReader(data), int64(len(data)))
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
