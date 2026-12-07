//go:build mygo_v0_pending

package app

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gotero/web"
)

func hasTranslatorFiles(dir string) bool {
	des, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, de := range des {
		name := de.Name()
		if de.IsDir() || !strings.HasSuffix(name, ".js") || strings.HasPrefix(name, ".") {
			continue
		}
		return true
	}
	return false
}

func installBundledTranslators(dir string) error {
	if hasTranslatorFiles(dir) {
		return nil
	}
	bundle, err := web.TranslatorBundle()
	if err != nil {
		return fmt.Errorf("translate: read bundled translators: %w", err)
	}
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return fmt.Errorf("translate: %w", err)
	}
	tmp, err := os.MkdirTemp(parent, ".translators-")
	if err != nil {
		return fmt.Errorf("translate: %w", err)
	}
	ok := false
	defer func() {
		if !ok {
			os.RemoveAll(tmp)
		}
	}()
	if err := unzipTranslators(bundle, tmp); err != nil {
		return err
	}
	if err := os.Remove(dir); err != nil && !os.IsNotExist(err) {
		return moveTranslators(tmp, dir)
	}
	if err := os.Rename(tmp, dir); err != nil {
		return fmt.Errorf("translate: %w", err)
	}
	ok = true
	return nil
}

func moveTranslators(tmp, dir string) error {
	des, err := os.ReadDir(tmp)
	if err != nil {
		return fmt.Errorf("translate: %w", err)
	}
	for _, de := range des {
		if err := os.Rename(filepath.Join(tmp, de.Name()), filepath.Join(dir, de.Name())); err != nil {
			return fmt.Errorf("translate: %w", err)
		}
	}
	return nil
}

func unzipTranslators(bundle []byte, dest string) error {
	zr, err := zip.NewReader(bytes.NewReader(bundle), int64(len(bundle)))
	if err != nil {
		return fmt.Errorf("translate: %w", err)
	}
	if len(zr.File) == 0 {
		return errors.New("translate: bundled translators are empty")
	}
	for _, f := range zr.File {
		if !safeTranslatorName(f.Name) {
			return fmt.Errorf("translate: unsafe bundled entry %q", f.Name)
		}
		rc, err := f.Open()
		if err != nil {
			return fmt.Errorf("translate: %w", err)
		}
		out, err := os.OpenFile(filepath.Join(dest, f.Name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			rc.Close()
			return fmt.Errorf("translate: %w", err)
		}
		_, err = io.Copy(out, rc)
		if cerr := out.Close(); cerr != nil && err == nil {
			err = cerr
		}
		rc.Close()
		if err != nil {
			return fmt.Errorf("translate: %w", err)
		}
	}
	return nil
}

func safeTranslatorName(name string) bool {
	if name == "" || name != filepath.Base(name) {
		return false
	}
	if strings.ContainsAny(name, `/\`) || strings.HasPrefix(name, ".") {
		return false
	}
	if !strings.HasSuffix(name, ".js") {
		return false
	}
	return filepath.IsLocal(name) && name == filepath.Clean(name)
}
