package wordint

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

//go:embed assets/Zotero.dotm
var dotmAsset []byte

//go:embed assets/Zotero.scpt
var scptAsset []byte

//go:embed assets/libZoteroWordIntegration.dylib
var dylibAsset []byte

const (
	installDylibName = "libZoteroWordIntegration.dylib"
	installSumSuffix = ".sha256"
)

var errInstallUnsupported = errors.New("Word 插件目前仅支持 macOS 与 Windows")

type InstallState struct {
	WordFound bool
	Installed bool
	Outdated  bool
}

func installWordAppPath() string {
	return "/Applications/Microsoft Word.app"
}

func installDotmPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("找不到用户主目录：%v", err)
	}
	return filepath.Join(home, "Library", "Group Containers", "UBF8T346G9.Office",
		"User Content.localized", "Startup.localized", "Word", "Zotero.dotm"), nil
}

func installScptPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("找不到用户主目录：%v", err)
	}
	return filepath.Join(home, "Library", "Application Scripts", "com.microsoft.Word", "Zotero.scpt"), nil
}

func installWriteFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".gotero-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Chmod(0o644); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

func installSHA(data []byte) string {
	s := sha256.Sum256(data)
	return hex.EncodeToString(s[:])
}

func installFileMatches(path string, want []byte) (bool, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return false, false
	}
	return true, installSHA(data) == installSHA(want)
}

func CheckInstall() InstallState {
	return installCheck()
}

func Install() error {
	return installRun()
}

func ExtractDylib(dataDir string) (string, error) {
	return installExtractDylib(dataDir)
}

func Uninstall() error {
	return installRemove()
}
