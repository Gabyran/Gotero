package sync

import (
	"context"
	"io"
)

// RemoteStorage is the storage backend contract shared by WebDAVClient and
// S3Client for Gotero's lock-free full-library sync (gotero-sync/<device-id>/)
// and attachment sync (zotero/<KEY>.zip).
type RemoteStorage interface {
	Sub(subPath string) RemoteStorage
	EnsureRoot(ctx context.Context) error
	EnsureDir(ctx context.Context, relPath string) error
	Put(ctx context.Context, name string, body io.Reader, contentType string) error
	PutBytes(ctx context.Context, name string, data []byte, contentType string) error
	Get(ctx context.Context, name string) (io.ReadCloser, error)
	GetBytes(ctx context.Context, name string) ([]byte, error)
	Delete(ctx context.Context, name string) error
	List(ctx context.Context, relPath string, recursive bool) ([]DAVResource, error)
	Properties(ctx context.Context, key string) (mtime int64, hash string, ok bool, err error)
	PutProperties(ctx context.Context, key string, mtime int64, hash string) error
}

type webdavRemoteAdapter struct {
	c *WebDAVClient
}

// WebDAVRemote adapts a *WebDAVClient to RemoteStorage.
func WebDAVRemote(c *WebDAVClient) RemoteStorage {
	if c == nil {
		return nil
	}
	return webdavRemoteAdapter{c: c}
}

func (a webdavRemoteAdapter) Sub(subPath string) RemoteStorage {
	return webdavRemoteAdapter{c: a.c.Sub(subPath)}
}

func (a webdavRemoteAdapter) EnsureRoot(ctx context.Context) error {
	return a.c.EnsureRoot(ctx)
}

func (a webdavRemoteAdapter) EnsureDir(ctx context.Context, relPath string) error {
	return a.c.EnsureDir(ctx, relPath)
}

func (a webdavRemoteAdapter) Put(ctx context.Context, name string, body io.Reader, contentType string) error {
	return a.c.Put(ctx, name, body, contentType)
}

func (a webdavRemoteAdapter) PutBytes(ctx context.Context, name string, data []byte, contentType string) error {
	return a.c.PutBytes(ctx, name, data, contentType)
}

func (a webdavRemoteAdapter) Get(ctx context.Context, name string) (io.ReadCloser, error) {
	return a.c.Get(ctx, name)
}

func (a webdavRemoteAdapter) GetBytes(ctx context.Context, name string) ([]byte, error) {
	return a.c.GetBytes(ctx, name)
}

func (a webdavRemoteAdapter) Delete(ctx context.Context, name string) error {
	return a.c.Delete(ctx, name)
}

func (a webdavRemoteAdapter) List(ctx context.Context, relPath string, recursive bool) ([]DAVResource, error) {
	if !recursive {
		return a.c.Propfind(ctx, relPath, "1")
	}
	if a.c.skipDepthInfinity() {
		return a.c.Propfind(ctx, relPath, "1")
	}
	resources, err := a.c.Propfind(ctx, relPath, "infinity")
	if err != nil && (IsStatus(err, 400) || IsStatus(err, 403) || IsStatus(err, 405) || IsStatus(err, 501)) {
		a.c.markNoDepthInfinity()
		return a.c.Propfind(ctx, relPath, "1")
	}
	return resources, err
}

func (a webdavRemoteAdapter) Properties(ctx context.Context, key string) (int64, string, bool, error) {
	return a.c.Properties(ctx, key)
}

func (a webdavRemoteAdapter) PutProperties(ctx context.Context, key string, mtime int64, hash string) error {
	return a.c.PutProperties(ctx, key, mtime, hash)
}
