//go:build darwin

package wordint

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func installCheck() InstallState {
	var st InstallState
	if _, err := os.Stat(installWordAppPath()); err == nil {
		st.WordFound = true
	}
	dotm, err := installDotmPath()
	if err != nil {
		return st
	}
	scpt, err := installScptPath()
	if err != nil {
		return st
	}
	dotmOK, dotmSame := installFileMatches(dotm, dotmAsset)
	scptOK, scptSame := installFileMatches(scpt, scptAsset)
	st.Installed = dotmOK && scptOK
	st.Outdated = st.Installed && (!dotmSame || !scptSame)
	return st
}

func installRun() error {
	dotm, err := installDotmPath()
	if err != nil {
		return err
	}
	if err := installWriteFile(dotm, dotmAsset); err != nil {
		return fmt.Errorf("没法把模板放进 Word 的启动文件夹：%v", err)
	}
	scpt, err := installScptPath()
	if err != nil {
		return err
	}
	if err := installWriteFile(scpt, scptAsset); err != nil {
		return fmt.Errorf("没法把脚本放进 Word 的脚本文件夹：%v", err)
	}
	return nil
}

func installRemove() error {
	dotm, err := installDotmPath()
	if err != nil {
		return err
	}
	scpt, err := installScptPath()
	if err != nil {
		return err
	}
	var first error
	for _, path := range []string{dotm, scpt} {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) && first == nil {
			first = err
		}
	}
	return first
}

func installExtractDylib(dataDir string) (string, error) {
	if dataDir == "" {
		return "", errors.New("没有数据目录，放不了 Word 组件")
	}
	dir := filepath.Join(dataDir, "word")
	path := filepath.Join(dir, installDylibName)
	sumPath := path + installSumSuffix
	want := installSHA(dylibAsset)
	if recorded, err := os.ReadFile(sumPath); err == nil && strings.TrimSpace(string(recorded)) == want {
		if _, err := os.Stat(path); err == nil {
			return path, nil
		}
	}
	if err := installWriteFile(path, dylibAsset); err != nil {
		return "", fmt.Errorf("没法写入 Word 组件：%v", err)
	}
	out, err := exec.Command("/usr/bin/codesign", "-s", "-", "-f", path).CombinedOutput()
	if err != nil {
		os.Remove(path)
		os.Remove(sumPath)
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			return "", fmt.Errorf("没法给 Word 组件签名：%v", err)
		}
		return "", fmt.Errorf("没法给 Word 组件签名：%v（%s）", err, msg)
	}
	if err := installWriteFile(sumPath, []byte(want+"\n")); err != nil {
		return "", fmt.Errorf("没法记录 Word 组件版本：%v", err)
	}
	return path, nil
}
