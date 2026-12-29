package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gotero/internal/connector"
	"gotero/internal/translate"
)

const (
	prefImportNewCollection = "import.createNewCollection"
	importFilesTitle        = "导入文件"
	importRunning           = "导入…"
)

func (a *App) importIntoNewCollection() bool {
	return a.st.Pref(prefImportNewCollection, "true") != "false"
}

func (a *App) importPaths(paths []string) {
	lib, target := a.importDestination(context.Background())
	a.setStatus(importRunning)
	a.bg(func() {
		var ok, failed, items int
		var attach importAttachReport
		var merges []*bibMergeJob
		for _, path := range paths {
			out, err := a.importOneFile(path, lib, target)
			if err != nil {
				failed++
				a.logf("import %s: %v", filepath.Base(path), err)
				continue
			}
			if out.merge != nil {
				merges = append(merges, out.merge)
				continue
			}
			ok++
			items += out.items
			attach.merge(out.attach)
		}
		a.logAttachmentProblems(attach)
		var msgs []string
		if ok+failed > 0 {
			msgs = append(msgs, importSummary(len(paths), ok, items, failed, attach))
		}
		if len(merges) > 0 {
			msgs = append(msgs, bibMergeWaitingText(merges))
		}
		a.setStatus(strings.Join(msgs, " · "))
		a.queueBibMerges(merges)
	})
}

func importSummary(files, ok, items, failed int, attach importAttachReport) string {
	msg := "导入完成：已导入 " + itoa(items) + " 个条目" + attachSummary(attach)
	if failed == 0 && files == 1 {
		return msg
	}
	msg = "导入完成：" + itoa(ok) + " 个文件，已导入 " + itoa(items) + " 个条目"
	if failed > 0 {
		msg += "；" + itoa(failed) + " 个文件导入出错"
	}
	return msg + attachSummary(attach)
}

type importFileOutcome struct {
	items  int
	attach importAttachReport
	merge  *bibMergeJob
}

func (a *App) importOneFile(path string, lib int, target int64) (importFileOutcome, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return importFileOutcome{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	tr, release, err := a.translator(ctx)
	if err != nil {
		a.logf("translate: %v", err)
		return importFileOutcome{}, errors.New("识别出错：" + err.Error())
	}
	defer release()
	res, err := tr.Import(ctx, data, translate.ImportOptions{Filename: filepath.Base(path), KeepCitationKeys: true, KeepUnknownFields: true})
	if err != nil {
		a.logf("import: %v", err)
		return importFileOutcome{}, errors.New("导入出错：" + err.Error())
	}
	name := ""
	if a.importIntoNewCollection() {
		name = importCollectionName(path)
	}
	job := &bibMergeJob{name: filepath.Base(path), baseDir: filepath.Dir(path), lib: lib, target: target, collName: name, res: *res}
	if needed, err := a.bibMergeNeeded(ctx, path, job); needed || err != nil {
		return importFileOutcome{merge: job}, err
	}
	n, attach, err := a.saveTranslatedImport(ctx, lib, target, *res, name, filepath.Dir(path), false)
	return importFileOutcome{items: n, attach: attach}, err
}

func importCollectionName(path string) string {
	base := filepath.Base(path)
	return strings.TrimSpace(strings.TrimSuffix(base, filepath.Ext(base)))
}

func (a *App) saveTranslatedInto(ctx context.Context, items []translate.Item, collName string) (int, error) {
	return a.saveTranslatedTree(ctx, items, collName, nil)
}

func (a *App) saveTranslatedTree(ctx context.Context, items []translate.Item, collName string, colls []translate.Collection) (int, error) {
	lib, target := a.importDestination(ctx)
	return a.saveTranslatedTreeIn(ctx, lib, target, items, collName, colls, false)
}

func (a *App) saveTranslatedTreeIn(ctx context.Context, lib int, target int64, items []translate.Item, collName string, colls []translate.Collection, forceTagType bool) (int, error) {
	n, _, err := a.saveTranslatedImport(ctx, lib, target, translate.ImportResult{Items: items, Collections: colls}, collName, "", forceTagType)
	return n, err
}

type savedImport struct {
	keys       []string
	collection int64
	attach     importAttachReport
}

func (a *App) saveTranslatedImport(ctx context.Context, lib int, target int64, res translate.ImportResult, collName, baseDir string, forceTagType bool) (int, importAttachReport, error) {
	out, err := a.saveImport(ctx, lib, target, res, collName, baseDir, forceTagType)
	return len(out.keys), out.attach, err
}

func (a *App) saveImport(ctx context.Context, lib int, target int64, res translate.ImportResult, collName, baseDir string, forceTagType bool) (savedImport, error) {
	var out savedImport
	datas, err := toConnectorItems(res.Items)
	if err != nil {
		return out, err
	}
	out.attach.RenamedKeys, err = a.renameClashingCitationKeys(lib, datas)
	if err != nil {
		return out, err
	}
	prepared := a.translatedTags(a.withoutAssociatedFiles(datas), forceTagType)
	prePlaced := false
	if len(res.Collections) == 0 && len(prepared) > 0 && (collName != "" || target != 0) {
		root := target
		if collName != "" {
			name, err := a.uniqueImportCollectionName(int64(lib), collName)
			if err != nil {
				return out, err
			}
			id, err := a.st.CreateCollectionIn(int64(lib), name, 0)
			if err != nil {
				return out, err
			}
			root, out.collection = id, id
		}
		if root != 0 {
			if _, collKey, err := a.st.CollectionRef(root); err == nil && collKey != "" {
				for i := range prepared {
					if prepared[i].ParentItem == "" && prepared[i].ItemType != "annotation" {
						prepared[i].Collections = append(prepared[i].Collections, collKey)
					}
				}
				prePlaced = true
			}
		}
	}
	saved, err := a.st.SaveItems(ctx, lib, prepared)
	if err != nil {
		return out, err
	}
	for _, item := range saved {
		out.keys = append(out.keys, item.Key)
	}
	if !prePlaced {
		if err := a.placeImported(lib, target, collName, saved, res.Collections); err != nil {
			return out, err
		}
	}
	a.onUI(func() {
		a.refreshLibrary(a.sig().selID.Peek())
	})
	if len(res.Attachments) > 0 {
		out.attach.merge(a.importAttachments(lib, res.Attachments, baseDir))
		a.onUI(func() {
			a.refreshLibrary(a.sig().selID.Peek())
		})
	}
	return out, nil
}

func (a *App) importDestination(ctx context.Context) (int, int64) {
	cur := a.sig().cur.Peek()
	if cur.kind == "coll" {
		if lib, _, err := a.st.CollectionRef(cur.id); err == nil {
			return lib, cur.id
		}
	}
	return a.userLib(ctx), 0
}

func (a *App) placeImported(lib int, target int64, collName string, saved []connector.Item, colls []translate.Collection) error {
	root := target
	if collName != "" {
		name, err := a.uniqueImportCollectionName(int64(lib), collName)
		if err != nil {
			return err
		}
		id, err := a.st.CreateCollectionIn(int64(lib), name, 0)
		if err != nil {
			return err
		}
		root = id
	}
	if len(colls) > 0 {
		return a.importCollectionTree(lib, root, saved, colls)
	}
	if root == 0 {
		return nil
	}
	ids, err := a.savedImportIDs(lib, saved)
	if err != nil {
		return err
	}
	items := make([]int64, 0, len(saved))
	for _, it := range saved {
		if id := ids[it.Key]; id != 0 {
			items = append(items, id)
		}
	}
	if len(items) == 0 {
		return nil
	}
	_, err = a.st.AddToCollection(root, items)
	return err
}
