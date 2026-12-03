package sync

import (
	"context"
	"errors"
	"fmt"
)

type FullTextReport struct {
	Downloaded int
	Uploaded   int
	Failed     int
}

type FullTextSyncer struct {
	Client        *Client
	Store         FullTextStore
	Library       Store
	MaxBatchBytes int
	MaxBatchItems int
	Status        func(Status)
}

func (f *FullTextSyncer) maxBytes() int {
	if f.MaxBatchBytes > 0 {
		return f.MaxBatchBytes
	}
	return 500000
}

func (f *FullTextSyncer) maxItems() int {
	if f.MaxBatchItems > 0 {
		return f.MaxBatchItems
	}
	return 10
}

func (f *FullTextSyncer) status(msg string) {
	if f.Status != nil {
		f.Status(Status{Phase: PhaseFullText, Message: msg})
	}
}

func (f *FullTextSyncer) Sync(ctx context.Context, lib Library) (*FullTextReport, error) {
	if f.Client == nil || f.Store == nil {
		return nil, errors.New("sync: client and fulltext store required")
	}
	report := &FullTextReport{}
	if err := f.download(ctx, lib, report); err != nil {
		return report, err
	}
	if err := f.upload(ctx, lib, report); err != nil {
		return report, err
	}
	return report, nil
}

func (f *FullTextSyncer) download(ctx context.Context, lib Library, report *FullTextReport) error {
	version, err := f.Store.FullTextVersion(ctx, lib)
	if err != nil {
		return err
	}
	f.status("downloading full text")
	res, err := f.Client.GetFullTextVersions(ctx, lib, version)
	if err != nil {
		return err
	}
	for key, remoteVersion := range res.Versions {
		if err := ctx.Err(); err != nil {
			return err
		}
		_, localVersion, ok, err := f.Store.GetFullText(ctx, lib, key)
		if err != nil {
			return err
		}
		if ok && localVersion == remoteVersion {
			continue
		}
		data, itemVersion, err := f.Client.GetItemFullText(ctx, lib, key)
		if err != nil {
			return err
		}
		if data == nil {
			continue
		}
		content, _ := data["content"].(string)
		if err := f.Store.PutFullText(ctx, lib, key, content, itemVersion); err != nil {
			return err
		}
		report.Downloaded++
	}
	if err := f.Store.SetFullTextVersion(ctx, lib, res.LibraryVersion); err != nil {
		return err
	}
	if f.Library != nil {
		if err := f.Library.SetLibraryVersion(ctx, lib, res.LibraryVersion); err != nil {
			return err
		}
	}
	return nil
}

func (f *FullTextSyncer) upload(ctx context.Context, lib Library, report *FullTextReport) error {
	if f.Library == nil {
		return nil
	}
	version, err := f.Library.LibraryVersion(ctx, lib)
	if err != nil {
		return err
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		batch, err := f.Store.UnsyncedFullText(ctx, lib, f.maxItems(), f.maxBytes())
		if err != nil {
			return err
		}
		if len(batch) == 0 {
			return nil
		}
		f.status(fmt.Sprintf("uploading full text for %d items", len(batch)))
		result, newVersion, err := f.Client.SetFullText(ctx, lib, version, batch)
		if err != nil {
			if errors.Is(err, ErrPrecondition) {
				return ErrPrecondition
			}
			return err
		}
		version = newVersion
		if err := f.Library.SetLibraryVersion(ctx, lib, version); err != nil {
			return err
		}
		failed := make(map[string]bool)
		var synced []string
		for _, item := range batch {
			synced = append(synced, item.Key)
		}
		if result != nil {
			for _, fail := range result.Failed {
				failed[fail.Key] = true
				report.Failed++
			}
		}
		var ok []string
		for _, key := range synced {
			if !failed[key] {
				ok = append(ok, key)
			}
		}
		if len(ok) > 0 {
			if err := f.Store.MarkFullTextSynced(ctx, lib, ok, version); err != nil {
				return err
			}
			report.Uploaded += len(ok)
		}
		if err := f.Store.SetFullTextVersion(ctx, lib, version); err != nil {
			return err
		}
		if len(ok) == 0 {
			return fmt.Errorf("sync: no progress during full-text upload")
		}
	}
}
