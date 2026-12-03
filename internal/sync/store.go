package sync

import (
	"context"
	"io"
)

type Store interface {
	LibraryVersion(ctx context.Context, lib Library) (int, error)
	SetLibraryVersion(ctx context.Context, lib Library, version int) error
	StorageVersion(ctx context.Context, lib Library) (int, error)
	SetStorageVersion(ctx context.Context, lib Library, version int) error

	GetObject(ctx context.Context, lib Library, typ ObjectType, key string) (*Object, bool, error)
	PutObject(ctx context.Context, lib Library, typ ObjectType, obj *Object) error
	DeleteObject(ctx context.Context, lib Library, typ ObjectType, key string) error
	ListObjects(ctx context.Context, lib Library, typ ObjectType) ([]*Object, error)

	UnsyncedKeys(ctx context.Context, lib Library, typ ObjectType) ([]string, error)
	MarkSynced(ctx context.Context, lib Library, typ ObjectType, key string, version int) error

	QueuedKeys(ctx context.Context, lib Library, typ ObjectType) ([]string, error)
	QueueKeys(ctx context.Context, lib Library, typ ObjectType, keys ...string) error
	UnqueueKeys(ctx context.Context, lib Library, typ ObjectType, keys ...string) error

	DeletedKeys(ctx context.Context, lib Library, typ ObjectType) ([]string, error)
	AddDeleted(ctx context.Context, lib Library, typ ObjectType, key string) error
	RemoveDeleted(ctx context.Context, lib Library, typ ObjectType, keys ...string) error

	GetCache(ctx context.Context, lib Library, typ ObjectType, key string, version int) (map[string]any, bool, error)
	PutCache(ctx context.Context, lib Library, typ ObjectType, key string, version int, data map[string]any) error

	Settings(ctx context.Context, lib Library) (map[string]Setting, error)
	GetSetting(ctx context.Context, lib Library, key string) (Setting, bool, error)
	PutSetting(ctx context.Context, lib Library, key string, setting Setting) error
	DeleteSetting(ctx context.Context, lib Library, key string) error
}

type FileInfo struct {
	Exists  bool
	Size    int64
	ModTime int64
}

type FileStorage interface {
	Stat(ctx context.Context, key string) (FileInfo, error)
	Open(ctx context.Context, key string) (io.ReadCloser, error)
	Create(ctx context.Context, key string) (io.WriteCloser, error)
	SetModTime(ctx context.Context, key string, mtime int64) error
	Remove(ctx context.Context, key string) error
}

type FullTextItem struct {
	Key          string
	Content      string
	IndexedChars int
	TotalChars   int
	IndexedPages int
	TotalPages   int
}

type FullTextStore interface {
	FullTextVersion(ctx context.Context, lib Library) (int, error)
	SetFullTextVersion(ctx context.Context, lib Library, version int) error
	GetFullText(ctx context.Context, lib Library, itemKey string) (string, int, bool, error)
	PutFullText(ctx context.Context, lib Library, itemKey string, content string, version int) error
	UnsyncedFullText(ctx context.Context, lib Library, maxItems int, maxBytes int) ([]FullTextItem, error)
	MarkFullTextSynced(ctx context.Context, lib Library, keys []string, version int) error
}
