//go:build mygo_v0_pending

package app

import (
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"gotero/internal/translate"
)

func exportBundle(file string) (string, string) {
	base := filepath.Base(file)
	name := strings.TrimSuffix(base, filepath.Ext(base))
	dir := filepath.Join(filepath.Dir(file), name)
	return dir, filepath.Join(dir, base)
}

func (a *App) copyExportFiles(items []translate.Item, dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	files := filepath.Join(dir, "files")
	for _, item := range items {
		if item["itemType"] == "attachment" {
			a.copyExportFile(item, files)
		}
		list, _ := item["attachments"].([]any)
		for _, raw := range list {
			if att, ok := raw.(translate.Item); ok {
				a.copyExportFile(att, files)
			}
		}
	}
	return nil
}

func (a *App) copyExportFile(att translate.Item, dir string) {
	key, _ := att["key"].(string)
	mode, _ := att["linkMode"].(string)
	src, _ := att["localPath"].(string)
	if key == "" || src == "" || (mode != "imported_file" && mode != "imported_url") {
		return
	}
	name := filepath.Base(src)
	dst := filepath.Join(dir, key, name)
	if err := copyExportFile(src, dst); err != nil {
		a.logf("export: %v", err)
		return
	}
	att["defaultPath"] = path.Join("files", key, name)
}

func copyExportFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
