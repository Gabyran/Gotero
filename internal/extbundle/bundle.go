package extbundle

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

//go:embed assets/*
var embeddedAssets embed.FS

// ErrNotBundled is returned when the binary was built without embedded browser
// extension archives and no local development build was found.
var ErrNotBundled = errors.New("当前构建未内置浏览器扩展包，请先在仓库执行 cd extension && npm run build，或使用正式安装包")

const (
	extRootDirName  = "browser-extension"
	chromeAsset     = "assets/chrome.zip"
	firefoxZipAsset = "assets/firefox.zip"
	firefoxXPIAsset = "assets/firefox.xpi"

	chromeHashFile  = ".chrome.sha256"
	firefoxHashFile = ".firefox.sha256"
	xpiHashFile     = ".firefox-xpi.sha256"
)

// FirefoxTarget describes the prepared Firefox extension artifact on disk.
type FirefoxTarget struct {
	// Path is the file to reveal in the OS file manager (either gotero-capture.xpi
	// when SignedXPI is true, or manifest.json inside the unpacked directory).
	Path string
	// Dir is the containing directory.
	Dir string
	// SignedXPI reports whether Path points to a signed .xpi package that can be
	// dragged directly into Firefox for permanent installation.
	SignedXPI bool
}

// Source encapsulates where extension assets are read from (embedded FS by default,
// replaceable in tests).
type Source struct {
	Assets         fs.FS
	DevChromeDir   string
	DevFirefoxDir  string
	DevFirefoxXPI  string
}

func defaultSource() Source {
	return Source{
		Assets:        embeddedAssets,
		DevChromeDir:  os.Getenv("GOTERO_EXT_CHROME_DIR"),
		DevFirefoxDir: os.Getenv("GOTERO_EXT_FIREFOX_DIR"),
		DevFirefoxXPI: os.Getenv("GOTERO_EXT_FIREFOX_XPI"),
	}
}

// HasSignedFirefoxXPI reports whether the current build carries a signed Firefox .xpi.
func HasSignedFirefoxXPI() bool {
	return defaultSource().HasSignedFirefoxXPI()
}

// HasSignedFirefoxXPI reports whether s carries a signed Firefox .xpi.
func (s Source) HasSignedFirefoxXPI() bool {
	if len(s.readAsset(firefoxXPIAsset)) > 0 {
		return true
	}
	if p := s.findDevXPI(); p != "" {
		return true
	}
	return false
}

// EnsureChromeDir ensures the unpacked Chrome/Edge extension directory exists
// under <dataDir>/browser-extension/chrome and matches the bundled archive version.
func EnsureChromeDir(dataDir string) (string, error) {
	return defaultSource().EnsureChromeDir(dataDir)
}

// EnsureChromeDir prepares the Chrome/Edge extension directory from s.
func (s Source) EnsureChromeDir(dataDir string) (string, error) {
	if raw := s.readAsset(chromeAsset); len(raw) > 0 {
		if strings.TrimSpace(dataDir) == "" {
			return "", errors.New("数据目录为空，无法释放浏览器扩展")
		}
		base := filepath.Join(dataDir, extRootDirName)
		target := filepath.Join(base, "chrome")
		if err := extractZipIfChanged(raw, base, target, filepath.Join(base, chromeHashFile)); err != nil {
			return "", err
		}
		return target, nil
	}
	if dev := s.findDevDir(s.DevChromeDir, "chrome"); dev != "" {
		return dev, nil
	}
	return "", ErrNotBundled
}

// EnsureFirefoxTarget ensures the Firefox extension artifact (signed .xpi if
// present, otherwise unpacked manifest.json) is ready on disk.
func EnsureFirefoxTarget(dataDir string) (FirefoxTarget, error) {
	return defaultSource().EnsureFirefoxTarget(dataDir)
}

// EnsureFirefoxTarget prepares the Firefox extension artifact from s.
func (s Source) EnsureFirefoxTarget(dataDir string) (FirefoxTarget, error) {
	if raw := s.readAsset(firefoxXPIAsset); len(raw) > 0 {
		if strings.TrimSpace(dataDir) == "" {
			return FirefoxTarget{}, errors.New("数据目录为空，无法释放浏览器扩展")
		}
		base := filepath.Join(dataDir, extRootDirName)
		xpiPath := filepath.Join(base, "gotero-capture.xpi")
		if err := writeFileIfChanged(raw, xpiPath, filepath.Join(base, xpiHashFile)); err != nil {
			return FirefoxTarget{}, err
		}
		return FirefoxTarget{Path: xpiPath, Dir: base, SignedXPI: true}, nil
	}
	if p := s.findDevXPI(); p != "" {
		return FirefoxTarget{Path: p, Dir: filepath.Dir(p), SignedXPI: true}, nil
	}
	if raw := s.readAsset(firefoxZipAsset); len(raw) > 0 {
		if strings.TrimSpace(dataDir) == "" {
			return FirefoxTarget{}, errors.New("数据目录为空，无法释放浏览器扩展")
		}
		base := filepath.Join(dataDir, extRootDirName)
		target := filepath.Join(base, "firefox")
		if err := extractZipIfChanged(raw, base, target, filepath.Join(base, firefoxHashFile)); err != nil {
			return FirefoxTarget{}, err
		}
		return FirefoxTarget{
			Path:      filepath.Join(target, "manifest.json"),
			Dir:       target,
			SignedXPI: false,
		}, nil
	}
	if dev := s.findDevDir(s.DevFirefoxDir, "firefox"); dev != "" {
		return FirefoxTarget{
			Path:      filepath.Join(dev, "manifest.json"),
			Dir:       dev,
			SignedXPI: false,
		}, nil
	}
	return FirefoxTarget{}, ErrNotBundled
}

func (s Source) readAsset(name string) []byte {
	if s.Assets == nil {
		return nil
	}
	raw, err := fs.ReadFile(s.Assets, name)
	if err != nil || len(raw) == 0 {
		return nil
	}
	return raw
}

func (s Source) findDevXPI() string {
	if p := strings.TrimSpace(s.DevFirefoxXPI); p != "" {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

func (s Source) findDevDir(override, target string) string {
	candidates := make([]string, 0, 5)
	if p := strings.TrimSpace(override); p != "" {
		candidates = append(candidates, p)
	}
	if wd, err := os.Getwd(); err == nil && wd != "" {
		cur := wd
		for i := 0; i < 4; i++ {
			candidates = append(candidates, filepath.Join(cur, "extension", "dist", target))
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			cur = parent
		}
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, "browser-extension", target),
			filepath.Join(exeDir, "..", "Resources", "browser-extension", target),
		)
	}
	for _, cand := range candidates {
		abs, err := filepath.Abs(cand)
		if err != nil {
			continue
		}
		if st, err := os.Stat(filepath.Join(abs, "manifest.json")); err == nil && !st.IsDir() {
			return abs
		}
	}
	return ""
}

func sha256Hex(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func writeFileIfChanged(raw []byte, destPath, hashPath string) error {
	want := sha256Hex(raw)
	if existing, err := os.ReadFile(hashPath); err == nil && strings.TrimSpace(string(existing)) == want {
		if st, err := os.Stat(destPath); err == nil && !st.IsDir() {
			return nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return fmt.Errorf("创建扩展目录失败: %w", err)
	}
	tmp := destPath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return fmt.Errorf("写入扩展包失败: %w", err)
	}
	if err := os.Rename(tmp, destPath); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("更新扩展包失败: %w", err)
	}
	if err := os.WriteFile(hashPath, []byte(want+"\n"), 0o644); err != nil {
		return fmt.Errorf("写入扩展版本标记失败: %w", err)
	}
	return nil
}

func extractZipIfChanged(raw []byte, baseDir, targetDir, hashPath string) error {
	want := sha256Hex(raw)
	if existing, err := os.ReadFile(hashPath); err == nil && strings.TrimSpace(string(existing)) == want {
		if st, err := os.Stat(filepath.Join(targetDir, "manifest.json")); err == nil && !st.IsDir() {
			return nil
		}
	}
	if err := os.MkdirAll(baseDir, 0o755); err != nil {
		return fmt.Errorf("创建扩展目录失败: %w", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return fmt.Errorf("读取内置扩展压缩包失败: %w", err)
	}

	tmpDir, err := os.MkdirTemp(baseDir, ".unpack-*")
	if err != nil {
		return fmt.Errorf("创建临时解压目录失败: %w", err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(tmpDir)
		}
	}()

	cleanRoot := filepath.Clean(tmpDir) + string(os.PathSeparator)
	hasManifest := false
	for _, f := range zr.File {
		if f.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("扩展压缩包包含不允许的符号链接: %s", f.Name)
		}
		rel := filepath.Clean(filepath.FromSlash(f.Name))
		if rel == "." || rel == "" {
			continue
		}
		if filepath.IsAbs(rel) || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || rel == ".." {
			return fmt.Errorf("扩展压缩包包含非法路径: %s", f.Name)
		}
		dest := filepath.Join(tmpDir, rel)
		if !strings.HasPrefix(dest, cleanRoot) {
			return fmt.Errorf("扩展压缩包路径越界: %s", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(dest, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		if err := extractSingleZipFile(f, dest); err != nil {
			return err
		}
		if rel == "manifest.json" {
			hasManifest = true
		}
	}
	if !hasManifest {
		return errors.New("内置扩展压缩包缺少 manifest.json")
	}

	backupDir := ""
	if _, err := os.Stat(targetDir); err == nil {
		backupDir = targetDir + ".old"
		_ = os.RemoveAll(backupDir)
		if err := os.Rename(targetDir, backupDir); err != nil {
			return fmt.Errorf("替换旧扩展目录失败: %w", err)
		}
	}
	if err := os.Rename(tmpDir, targetDir); err != nil {
		if backupDir != "" {
			_ = os.Rename(backupDir, targetDir)
		}
		return fmt.Errorf("部署新扩展目录失败: %w", err)
	}
	cleanup = false
	if backupDir != "" {
		_ = os.RemoveAll(backupDir)
	}
	if err := os.WriteFile(hashPath, []byte(want+"\n"), 0o644); err != nil {
		return fmt.Errorf("写入扩展版本标记失败: %w", err)
	}
	return nil
}

func extractSingleZipFile(f *zip.File, dest string) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()

	out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, rc)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}
