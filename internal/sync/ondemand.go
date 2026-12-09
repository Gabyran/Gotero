package sync

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	DownloadModePrefKey        = "sync.webdav.downloadMode"
	DownloadModeAtSync         = "atSync"
	DownloadModeOnDemand       = "onDemand"
	settingPrefixConfirmedFile = "_gotero_webdav_file_confirmed:"
)

type EvictReport struct {
	ScannedDirs      int
	ScannedFiles     int
	TotalBytesBefore int64
	TotalBytesAfter  int64
	EvictedKeys      []string
	EvictedCount     int
	FreedBytes       int64
	SkippedUnsafe    int
}

type evictCandidate struct {
	key     string
	dir     string
	bytes   int64
	modTime time.Time
}

func confirmedRemoteFileSettingKey(targetKey, attKey string) string {
	return settingPrefixConfirmedFile + strings.TrimSpace(targetKey) + "|" + strings.TrimSpace(attKey)
}

func SaveConfirmedRemoteFileHash(ctx context.Context, st Store, lib Library, targetKey, attKey, md5Hex string) error {
	if st == nil || strings.TrimSpace(targetKey) == "" || strings.TrimSpace(attKey) == "" || strings.TrimSpace(md5Hex) == "" {
		return nil
	}
	lib = normalizeLibrary(lib)
	return st.PutSetting(ctx, lib, confirmedRemoteFileSettingKey(targetKey, attKey), Setting{
		Value:  strings.TrimSpace(md5Hex),
		Synced: true,
	})
}

func GetConfirmedRemoteFileHash(ctx context.Context, st Store, lib Library, targetKey, attKey string) (string, bool, error) {
	if st == nil || strings.TrimSpace(targetKey) == "" || strings.TrimSpace(attKey) == "" {
		return "", false, nil
	}
	lib = normalizeLibrary(lib)
	stVal, ok, err := st.GetSetting(ctx, lib, confirmedRemoteFileSettingKey(targetKey, attKey))
	if err != nil || !ok {
		return "", false, err
	}
	s, _ := stVal.Value.(string)
	s = strings.TrimSpace(s)
	if s == "" {
		return "", false, nil
	}
	return s, true, nil
}

func DeleteConfirmedRemoteFileHash(ctx context.Context, st Store, lib Library, targetKey, attKey string) error {
	if st == nil || strings.TrimSpace(targetKey) == "" || strings.TrimSpace(attKey) == "" {
		return nil
	}
	lib = normalizeLibrary(lib)
	return st.DeleteSetting(ctx, lib, confirmedRemoteFileSettingKey(targetKey, attKey))
}

func (s *WebDAVFullSyncer) remoteTargetKey() string {
	if tk := strings.TrimSpace(s.RemoteTargetKey); tk != "" {
		return tk
	}
	if s.Remote != nil {
		if wa, ok := s.Remote.(webdavRemoteAdapter); ok && wa.c != nil {
			if norm, err := NormalizeWebDAVURL(wa.c.RootURL); err == nil {
				return norm
			}
			if u := strings.TrimSpace(wa.c.RootURL); u != "" {
				return u
			}
		}
		if s3c, ok := s.Remote.(*S3Client); ok && s3c != nil {
			if k := strings.TrimSpace(S3Config{
				Endpoint: s3c.Endpoint,
				Bucket:   s3c.Bucket,
				Prefix:   s3c.Prefix,
			}.CanonicalKey()); k != "" {
				return k
			}
		}
	}
	if s.WebDAV != nil {
		if norm, err := NormalizeWebDAVURL(s.WebDAV.RootURL); err == nil {
			return norm
		}
		if u := strings.TrimSpace(s.WebDAV.RootURL); u != "" {
			return u
		}
	}
	if s.FileWebDAV != nil {
		if norm, err := NormalizeWebDAVURL(s.FileWebDAV.RootURL); err == nil {
			return norm
		}
		if u := strings.TrimSpace(s.FileWebDAV.RootURL); u != "" {
			return u
		}
	}
	return "default"
}

func EvictAttachmentCache(storageDir string, maxBytes int64, isSafeToEvict func(attKey string) bool) (EvictReport, error) {
	var report EvictReport
	if strings.TrimSpace(storageDir) == "" {
		return report, nil
	}
	entries, err := os.ReadDir(storageDir)
	if err != nil {
		if os.IsNotExist(err) {
			return report, nil
		}
		return report, err
	}

	var candidates []evictCandidate
	var totalBytes int64

	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		key := ent.Name()
		if key == "" || strings.HasPrefix(key, ".") {
			continue
		}
		subDir := filepath.Join(storageDir, key)
		var dirBytes int64
		var latest time.Time
		fileCount := 0
		walkErr := filepath.WalkDir(subDir, func(_ string, d fs.DirEntry, werr error) error {
			if werr != nil {
				return werr
			}
			if d.IsDir() {
				return nil
			}
			info, ierr := d.Info()
			if ierr != nil {
				return ierr
			}
			fileCount++
			dirBytes += info.Size()
			if mt := info.ModTime(); mt.After(latest) {
				latest = mt
			}
			return nil
		})
		if walkErr != nil {
			return report, walkErr
		}
		if latest.IsZero() {
			if info, ierr := ent.Info(); ierr == nil {
				latest = info.ModTime()
			}
		}

		report.ScannedDirs++
		report.ScannedFiles += fileCount
		totalBytes += dirBytes

		if isSafeToEvict == nil || !isSafeToEvict(key) {
			report.SkippedUnsafe++
			continue
		}
		candidates = append(candidates, evictCandidate{
			key:     key,
			dir:     subDir,
			bytes:   dirBytes,
			modTime: latest,
		})
	}

	report.TotalBytesBefore = totalBytes
	report.TotalBytesAfter = totalBytes
	if maxBytes < 0 {
		maxBytes = 0
	}
	if totalBytes <= maxBytes {
		return report, nil
	}

	sort.Slice(candidates, func(i, j int) bool {
		if !candidates[i].modTime.Equal(candidates[j].modTime) {
			return candidates[i].modTime.Before(candidates[j].modTime)
		}
		return candidates[i].key < candidates[j].key
	})

	for _, c := range candidates {
		if totalBytes <= maxBytes {
			break
		}
		if err := os.RemoveAll(c.dir); err != nil {
			report.TotalBytesAfter = totalBytes
			return report, err
		}
		totalBytes -= c.bytes
		report.EvictedKeys = append(report.EvictedKeys, c.key)
		report.EvictedCount++
		report.FreedBytes += c.bytes
	}
	report.TotalBytesAfter = totalBytes
	return report, nil
}

func (s *WebDAVFullSyncer) syncFilesTracked(ctx context.Context, lib Library, downloadOnDemand bool) (*FileReport, int, error) {
	if s.Store == nil || s.Files == nil || s.fileRemote() == nil {
		return nil, 0, errors.New("sync: store, file storage and webdav client required")
	}
	rem := s.fileRemote()
	targetKey := s.remoteTargetKey()
	fs := &FileSyncer{
		Store:  s.Store,
		Files:  s.Files,
		Mode:   FileModeWebDAV,
		Remote: rem,
		Status: s.Status,
		Now:    s.Now,
	}
	report := &FileReport{}
	skippedOnDemand := 0

	items, err := s.Store.ListObjects(ctx, lib, TypeItem)
	if err != nil {
		return report, 0, err
	}
	webdavEnsured := false

	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return report, skippedOnDemand, err
		}
		if boolField(item.Data, "deleted") {
			continue
		}
		info, ok := GetAttachmentInfo(item.Data)
		if !ok {
			continue
		}
		stat, err := s.Files.Stat(ctx, item.Key)
		if err != nil {
			report.Failed++
			continue
		}

		if !stat.Exists {
			if downloadOnDemand {
				if info.MD5 != "" || info.MTime != 0 {
					report.Skipped++
					skippedOnDemand++
					continue
				}
				_, _, rok, rerr := rem.Properties(ctx, item.Key)
				if rerr != nil {
					report.Failed++
					continue
				}
				if rok {
					report.Skipped++
					skippedOnDemand++
					continue
				}
				report.Skipped++
				continue
			}

			remoteMD5 := info.MD5
			remoteMTime := info.MTime
			mtime, hash, rok, rerr := rem.Properties(ctx, item.Key)
			if rerr != nil {
				report.Failed++
				continue
			}
			if rok {
				remoteMD5 = hash
				remoteMTime = mtime
			}
			if remoteMD5 == "" && remoteMTime == 0 {
				report.Skipped++
				continue
			}
			if derr := fs.download(ctx, lib, item, remoteMD5, remoteMTime, report); derr != nil {
				report.Failed++
				continue
			}
			if actualMD5, herr := fs.hashLocal(ctx, item.Key); herr == nil && actualMD5 != "" && (remoteMD5 == "" || actualMD5 == remoteMD5) {
				_ = SaveConfirmedRemoteFileHash(ctx, s.Store, lib, targetKey, item.Key, actualMD5)
			}
			_ = s.Store.MarkSynced(ctx, lib, TypeItem, item.Key, 0)
			continue
		}

		remoteMD5 := info.MD5
		remoteMTime := info.MTime
		mtime, hash, rok, rerr := rem.Properties(ctx, item.Key)
		if rerr != nil {
			report.Failed++
			continue
		}
		if rok {
			remoteMD5 = hash
			remoteMTime = mtime
		} else {
			remoteMD5 = ""
			remoteMTime = 0
		}

		if remoteMTime != 0 && stat.ModTime == remoteMTime {
			report.Skipped++
			if rok && remoteMD5 != "" {
				if prev, hasPrev, _ := GetConfirmedRemoteFileHash(ctx, s.Store, lib, targetKey, item.Key); !hasPrev || prev != remoteMD5 {
					if localMD5, herr := fs.hashLocal(ctx, item.Key); herr == nil && localMD5 == remoteMD5 {
						_ = SaveConfirmedRemoteFileHash(ctx, s.Store, lib, targetKey, item.Key, remoteMD5)
					}
				}
			}
			_ = s.Store.MarkSynced(ctx, lib, TypeItem, item.Key, 0)
			continue
		}

		localMD5, err := fs.hashLocal(ctx, item.Key)
		if err != nil {
			report.Failed++
			continue
		}
		if remoteMD5 != "" && localMD5 == remoteMD5 {
			if remoteMTime != 0 && stat.ModTime != remoteMTime {
				if serr := s.Files.SetModTime(ctx, item.Key, remoteMTime); serr != nil {
					report.Failed++
					continue
				}
			}
			report.Skipped++
			if rok {
				_ = SaveConfirmedRemoteFileHash(ctx, s.Store, lib, targetKey, item.Key, remoteMD5)
			}
			_ = s.Store.MarkSynced(ctx, lib, TypeItem, item.Key, 0)
			continue
		}
		if (remoteMD5 == "" && remoteMTime == 0) || (remoteMTime != 0 && stat.ModTime > remoteMTime) {
			if uerr := fs.upload(ctx, lib, item, info, localMD5, stat, report, &webdavEnsured); uerr != nil {
				_ = DeleteConfirmedRemoteFileHash(ctx, s.Store, lib, targetKey, item.Key)
				report.Failed++
				continue
			}
			_ = SaveConfirmedRemoteFileHash(ctx, s.Store, lib, targetKey, item.Key, localMD5)
			_ = s.Store.MarkSynced(ctx, lib, TypeItem, item.Key, 0)
			continue
		}

		if derr := fs.download(ctx, lib, item, remoteMD5, remoteMTime, report); derr != nil {
			report.Failed++
			continue
		}
		if actualMD5, herr := fs.hashLocal(ctx, item.Key); herr == nil && actualMD5 != "" && (remoteMD5 == "" || actualMD5 == remoteMD5) {
			_ = SaveConfirmedRemoteFileHash(ctx, s.Store, lib, targetKey, item.Key, actualMD5)
			if item.Data == nil {
				item.Data = map[string]any{"key": item.Key}
			}
			item.Data["md5"] = actualMD5
			if remoteMTime != 0 {
				item.Data["mtime"] = remoteMTime
			}
			item.Synced = true
			_ = s.Store.PutObject(ctx, lib, TypeItem, item)
		}
	}
	return report, skippedOnDemand, nil
}

func (s *WebDAVFullSyncer) FetchAttachmentOnDemand(ctx context.Context, lib Library, attKey string) error {
	if s.Store == nil || s.Files == nil {
		return errors.New("sync: store and file storage required")
	}
	rem := s.fileRemote()
	if rem == nil {
		return errors.New("sync: webdav client not configured")
	}
	attKey = strings.TrimSpace(attKey)
	if attKey == "" {
		return errors.New("sync: attachment key is empty")
	}
	lib = normalizeLibrary(lib)
	targetKey := s.remoteTargetKey()

	obj, ok, err := s.Store.GetObject(ctx, lib, TypeItem, attKey)
	if err != nil {
		return err
	}
	if !ok || obj == nil {
		return fmt.Errorf("sync: attachment %s not found", attKey)
	}
	info, ok := GetAttachmentInfo(obj.Data)
	if !ok {
		return fmt.Errorf("sync: item %s is not a file attachment", attKey)
	}

	remoteMD5 := info.MD5
	remoteMTime := info.MTime
	if mtime, hash, pok, perr := rem.Properties(ctx, attKey); perr == nil && pok {
		if hash != "" {
			remoteMD5 = hash
		}
		if mtime != 0 {
			remoteMTime = mtime
		}
	}

	s.status(PhaseFiles, "downloading file "+attKey)
	rc, err := rem.Get(ctx, attKey+".zip")
	if err != nil {
		return err
	}
	zipData, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil {
		return err
	}

	zr, err := zip.NewReader(bytes.NewReader(zipData), int64(len(zipData)))
	if err != nil {
		return err
	}
	var zf *zip.File
	for _, f := range zr.File {
		if !f.FileInfo().IsDir() {
			zf = f
			break
		}
	}
	if zf == nil {
		return errors.New("sync: empty webdav zip")
	}

	frc, err := zf.Open()
	if err != nil {
		return err
	}
	payload, err := io.ReadAll(frc)
	_ = frc.Close()
	if err != nil {
		return err
	}

	sum := md5.Sum(payload)
	actualMD5 := hex.EncodeToString(sum[:])
	if remoteMD5 != "" && actualMD5 != remoteMD5 {
		return fmt.Errorf("sync: attachment %s md5 mismatch: got %s want %s", attKey, actualMD5, remoteMD5)
	}

	entryFilename := filepath.Base(strings.TrimSpace(zf.Name))
	if entryFilename == "." || entryFilename == "/" || entryFilename == "" {
		entryFilename = ""
	}
	if info.Filename == "" && entryFilename != "" {
		if err := s.Store.ApplyRemote(func() error {
			if obj.Data == nil {
				obj.Data = map[string]any{"key": attKey}
			}
			obj.Data["filename"] = entryFilename
			return s.Store.PutObject(ctx, lib, TypeItem, obj)
		}); err != nil {
			return err
		}
	}

	w, err := s.Files.Create(ctx, attKey)
	if err != nil {
		return err
	}
	if _, err := w.Write(payload); err != nil {
		_ = w.Close()
		_ = s.Files.Remove(ctx, attKey)
		return err
	}
	if err := w.Close(); err != nil {
		_ = s.Files.Remove(ctx, attKey)
		return err
	}
	if remoteMTime != 0 {
		if err := s.Files.SetModTime(ctx, attKey, remoteMTime); err != nil {
			_ = s.Files.Remove(ctx, attKey)
			return err
		}
	}

	return s.Store.ApplyRemote(func() error {
		latestObj, latestOK, getErr := s.Store.GetObject(ctx, lib, TypeItem, attKey)
		if getErr != nil {
			return getErr
		}
		if latestOK && latestObj != nil {
			obj = latestObj
		}
		if obj.Data == nil {
			obj.Data = map[string]any{"key": attKey}
		}
		if stringField(obj.Data, "filename") == "" && entryFilename != "" {
			obj.Data["filename"] = entryFilename
		}
		if actualMD5 != "" {
			obj.Data["md5"] = actualMD5
		}
		if remoteMTime != 0 {
			obj.Data["mtime"] = remoteMTime
		}
		obj.Synced = true
		if err := s.Store.PutObject(ctx, lib, TypeItem, obj); err != nil {
			return err
		}
		return SaveConfirmedRemoteFileHash(ctx, s.Store, lib, targetKey, attKey, actualMD5)
	})
}
