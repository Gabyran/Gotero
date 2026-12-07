//go:build mygo_v0_pending

package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

func convertLegacyDoc(path string) ([]byte, error) {
	if runtime.GOOS != "darwin" || path == "" {
		return nil, errors.New("当前系统没有可用的 .doc 转换器")
	}
	tool, err := exec.LookPath("textutil")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	info, err := exec.CommandContext(ctx, tool, "-info", path).Output()
	if err != nil || !bytes.Contains(info, []byte("Type:  Word format")) {
		return nil, errors.New("不是可识别的 Word 文件")
	}
	dir, err := os.MkdirTemp("", "gotero-doc-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	out := filepath.Join(dir, "converted.docx")
	if err := exec.CommandContext(ctx, tool, "-convert", "docx", "-output", out, path).Run(); err != nil {
		return nil, err
	}
	return os.ReadFile(out)
}
