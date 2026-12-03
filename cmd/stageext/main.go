package main

import (
	"archive/zip"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func main() {
	root, err := os.Getwd()
	if err != nil {
		fatalf("getwd: %v", err)
	}
	pairs := []struct {
		src string
		dst string
	}{
		{
			src: filepath.Join(root, "extension", "dist", "chrome"),
			dst: filepath.Join(root, "internal", "extbundle", "assets", "chrome.zip"),
		},
		{
			src: filepath.Join(root, "extension", "dist", "firefox"),
			dst: filepath.Join(root, "internal", "extbundle", "assets", "firefox.zip"),
		},
	}
	for _, p := range pairs {
		if err := zipDir(p.src, p.dst); err != nil {
			fatalf("stage %s -> %s: %v", p.src, p.dst, err)
		}
		info, _ := os.Stat(p.dst)
		fmt.Printf("staged %s (%d bytes)\n", p.dst, info.Size())
	}
}

func zipDir(srcDir, dstZip string) error {
	if _, err := os.Stat(filepath.Join(srcDir, "manifest.json")); err != nil {
		return fmt.Errorf("missing manifest.json in %s (run `cd extension && npm run build` first): %w", srcDir, err)
	}
	if err := os.MkdirAll(filepath.Dir(dstZip), 0o755); err != nil {
		return err
	}
	var files []string
	err := filepath.WalkDir(srcDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		files = append(files, rel)
		return nil
	})
	if err != nil {
		return err
	}
	sort.Strings(files)

	tmp := dstZip + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(out)
	for _, rel := range files {
		full := filepath.Join(srcDir, rel)
		f, err := os.Open(full)
		if err != nil {
			_ = zw.Close()
			_ = out.Close()
			_ = os.Remove(tmp)
			return err
		}
		hdr := &zip.FileHeader{
			Name:   filepath.ToSlash(strings.TrimPrefix(rel, "./")),
			Method: zip.Deflate,
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			_ = f.Close()
			_ = zw.Close()
			_ = out.Close()
			_ = os.Remove(tmp)
			return err
		}
		_, copyErr := io.Copy(w, f)
		_ = f.Close()
		if copyErr != nil {
			_ = zw.Close()
			_ = out.Close()
			_ = os.Remove(tmp)
			return copyErr
		}
	}
	if err := zw.Close(); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dstZip)
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
