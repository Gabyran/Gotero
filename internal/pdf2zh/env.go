package pdf2zh

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	// DefaultBabelDOCSpec pins the tested BabelDOC major/minor range on PyPI.
	DefaultBabelDOCSpec = "BabelDOC>=0.8.1,<1.0"
	// DefaultChinaPyPI is the default fast PyPI mirror for users in China.
	DefaultChinaPyPI = "https://pypi.tuna.tsinghua.edu.cn/simple"
	// DefaultChinaHFEndpoint is the default HuggingFace mirror for BabelDOC assets.
	DefaultChinaHFEndpoint = "https://hf-mirror.com"
	// DefaultUVVersion is the standalone uv release installed when uv is missing on PATH.
	DefaultUVVersion = "0.7.12"
)

// EnvStatus describes the availability of both built-in Go and BabelDOC engines.
type EnvStatus struct {
	Root            string `json:"root"`
	GoEngineReady   bool   `json:"goEngineReady"`
	BabelDOCReady   bool   `json:"babeldocReady"`
	BabelDOCManaged bool   `json:"babeldocManaged"`
	BabelDOCPath    string `json:"babeldocPath,omitempty"`
	BabelDOCVersion string `json:"babeldocVersion,omitempty"`
	UVPath          string `json:"uvPath,omitempty"`
	UVManaged       bool   `json:"uvManaged"`
	CacheDir        string `json:"cacheDir"`
	DiskBytes       int64  `json:"diskBytes"`
}

// InstallOptions controls one-click isolated BabelDOC installation via uv.
type InstallOptions struct {
	MirrorMode string // "china" (default) or "official"
	PyPIIndex  string // custom --index-url override
	HFEndpoint string // custom HF_ENDPOINT override
	SkipWarmup bool   // skip `babeldoc --warmup` asset download
	Package    string // defaults to DefaultBabelDOCSpec
	UVVersion  string // defaults to DefaultUVVersion
	Progress   func(Progress)
	HTTPClient *http.Client
}

// EnvManager manages Gotero's isolated <datadir>/pdf2zh environment.
type EnvManager struct {
	root       string
	lookPath   func(string) (string, error)
	runCmd     func(ctx context.Context, name string, args []string, env []string, onLine func(string)) error
	httpClient *http.Client
}

// DefaultRoot returns the isolated pdf2zh environment directory under dataDir.
func DefaultRoot(dataDir string) string {
	if strings.TrimSpace(dataDir) != "" {
		return filepath.Join(filepath.Clean(dataDir), "pdf2zh")
	}
	if dir, err := os.UserConfigDir(); err == nil && dir != "" {
		return filepath.Join(dir, "gotero", "pdf2zh")
	}
	return filepath.Join(os.TempDir(), "gotero-pdf2zh")
}

// NewEnvManager creates an environment manager rooted at DefaultRoot(dataDir).
func NewEnvManager(dataDir string) *EnvManager {
	return &EnvManager{
		root:       DefaultRoot(dataDir),
		lookPath:   exec.LookPath,
		runCmd:     runStreamingCommand,
		httpClient: &http.Client{Timeout: 10 * time.Minute},
	}
}

func (m *EnvManager) Root() string     { return m.root }
func (m *EnvManager) CacheDir() string { return filepath.Join(m.root, "cache") }
func (m *EnvManager) VenvDir() string  { return filepath.Join(m.root, "venv") }
func (m *EnvManager) BinDir() string   { return filepath.Join(m.root, "bin") }

func exeName(base string) string {
	if runtime.GOOS == "windows" {
		return base + ".exe"
	}
	return base
}

func (m *EnvManager) managedUVPath() string {
	return filepath.Join(m.BinDir(), exeName("uv"))
}

func (m *EnvManager) managedBabelDOCPath() string {
	if runtime.GOOS == "windows" {
		return filepath.Join(m.VenvDir(), "Scripts", "babeldoc.exe")
	}
	return filepath.Join(m.VenvDir(), "bin", "babeldoc")
}

func fileExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir()
}

// DetectBabelDOC locates a runnable babeldoc binary, preferring Gotero's managed
// isolated venv first, then checking system PATH.
func (m *EnvManager) DetectBabelDOC() (path string, managed bool) {
	p := m.managedBabelDOCPath()
	if fileExists(p) {
		return p, true
	}
	if m.lookPath != nil {
		if sys, err := m.lookPath("babeldoc"); err == nil && sys != "" {
			return sys, false
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		for _, cand := range []string{
			filepath.Join(home, ".local", "bin", exeName("babeldoc")),
		} {
			if fileExists(cand) {
				return cand, false
			}
		}
	}
	return "", false
}

// DetectUV locates uv either in Gotero's managed bin directory or on the host system.
func (m *EnvManager) DetectUV() (path string, managed bool) {
	p := m.managedUVPath()
	if fileExists(p) {
		return p, true
	}
	if m.lookPath != nil {
		if sys, err := m.lookPath("uv"); err == nil && sys != "" {
			return sys, false
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		for _, cand := range []string{
			filepath.Join(home, ".local", "bin", exeName("uv")),
			filepath.Join(home, ".cargo", "bin", exeName("uv")),
		} {
			if fileExists(cand) {
				return cand, false
			}
		}
	}
	return "", false
}

// Status returns the current environment status without running slow subprocesses.
func (m *EnvManager) Status() EnvStatus {
	st := EnvStatus{
		Root:          m.root,
		GoEngineReady: true,
		CacheDir:      m.CacheDir(),
		DiskBytes:     dirSize(m.root),
	}
	if bp, managed := m.DetectBabelDOC(); bp != "" {
		st.BabelDOCReady = true
		st.BabelDOCPath = bp
		st.BabelDOCManaged = managed
		if b, err := os.ReadFile(filepath.Join(m.root, "babeldoc.version")); err == nil && managed {
			st.BabelDOCVersion = strings.TrimSpace(string(b))
		}
	}
	if up, managed := m.DetectUV(); up != "" {
		st.UVPath = up
		st.UVManaged = managed
	}
	return st
}

// Install bootstraps an isolated Python 3.12 + BabelDOC environment under <datadir>/pdf2zh
// using uv (reusing system uv if present, otherwise downloading standalone uv).
func (m *EnvManager) Install(ctx context.Context, opts InstallOptions) (EnvStatus, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := os.MkdirAll(m.root, 0o755); err != nil {
		return EnvStatus{}, fmt.Errorf("pdf2zh: create root dir: %w", err)
	}
	lock, err := acquireFileLock(filepath.Join(m.root, ".install.lock"))
	if err != nil {
		return EnvStatus{}, fmt.Errorf("pdf2zh: acquire install lock: %w", err)
	}
	defer lock.Release()

	report := func(stage string, done, total int, msg string) {
		if opts.Progress != nil {
			opts.Progress(Progress{Stage: stage, Done: done, Total: total, Message: msg})
		}
	}

	// Step 1: Ensure uv binary exists.
	report("uv", 1, 4, "检查或准备 uv 运行时")
	uvPath, _ := m.DetectUV()
	if uvPath == "" {
		var dlErr error
		uvPath, dlErr = m.downloadUV(ctx, opts)
		if dlErr != nil {
			return EnvStatus{}, dlErr
		}
	}

	baseEnv := m.commandEnv(opts)

	// Step 2: Create isolated Python 3.12 virtual environment via uv (downloads standalone CPython if needed).
	report("venv", 2, 4, "创建隔离 Python 3.12 环境")
	if err := os.MkdirAll(m.CacheDir(), 0o755); err != nil {
		return EnvStatus{}, err
	}
	venvArgs := []string{"venv", "--python", "3.12", "--clear", m.VenvDir()}
	if err := m.runCmd(ctx, uvPath, venvArgs, baseEnv, nil); err != nil {
		return EnvStatus{}, fmt.Errorf("pdf2zh: create isolated python venv: %w", err)
	}

	// Step 3: Install BabelDOC into the isolated venv.
	report("install", 3, 4, "安装 BabelDOC 引擎（含 Rust 核心扩展）")
	pkg := strings.TrimSpace(opts.Package)
	if pkg == "" {
		pkg = DefaultBabelDOCSpec
	}
	pipArgs := []string{"pip", "install", "--python", m.venvPythonPath(), pkg}
	if idx := resolvedPyPIIndex(opts); idx != "" {
		pipArgs = append(pipArgs, "--index-url", idx)
	}
	if err := m.runCmd(ctx, uvPath, pipArgs, baseEnv, func(line string) {
		if strings.TrimSpace(line) != "" {
			report("install", 3, 4, truncateLine(line, 80))
		}
	}); err != nil {
		// If China mirror failed, retry once against official PyPI automatically.
		if resolvedPyPIIndex(opts) != "" && strings.TrimSpace(opts.PyPIIndex) == "" {
			fallbackArgs := []string{"pip", "install", "--python", m.venvPythonPath(), pkg}
			if retryErr := m.runCmd(ctx, uvPath, fallbackArgs, baseEnv, nil); retryErr != nil {
				return EnvStatus{}, fmt.Errorf("pdf2zh: install BabelDOC: %w (fallback: %v)", err, retryErr)
			}
		} else {
			return EnvStatus{}, fmt.Errorf("pdf2zh: install BabelDOC: %w", err)
		}
	}

	babelPath := m.managedBabelDOCPath()
	if !fileExists(babelPath) {
		return EnvStatus{}, fmt.Errorf("pdf2zh: babeldoc binary missing after install at %s", babelPath)
	}

	// Record version best-effort.
	var verBuf strings.Builder
	_ = m.runCmd(ctx, babelPath, []string{"--version"}, baseEnv, func(line string) {
		if verBuf.Len() == 0 {
			verBuf.WriteString(strings.TrimSpace(line))
		}
	})
	if v := strings.TrimSpace(verBuf.String()); v != "" {
		_ = os.WriteFile(filepath.Join(m.root, "babeldoc.version"), []byte(v+"\n"), 0o644)
	}

	// Step 4: Warmup DocLayout-YOLO ONNX & Noto font assets into managed cache.
	if !opts.SkipWarmup {
		report("warmup", 4, 4, "预热版面识别模型与字体资源")
		if err := m.runCmd(ctx, babelPath, []string{"--warmup"}, baseEnv, func(line string) {
			if strings.TrimSpace(line) != "" {
				report("warmup", 4, 4, truncateLine(line, 80))
			}
		}); err != nil {
			// Warmup failure is non-fatal (BabelDOC can fetch assets on first run); report clearly.
			return m.Status(), fmt.Errorf("pdf2zh: BabelDOC 已安装，但预热模型资源失败（可稍后重试或切换镜像）: %w", err)
		}
	} else {
		report("done", 4, 4, "BabelDOC 安装完成")
	}

	return m.Status(), nil
}

// Uninstall removes Gotero's isolated pdf2zh directory cleanly without touching user PDFs.
func (m *EnvManager) Uninstall() error {
	if m.root == "" {
		return nil
	}
	return os.RemoveAll(m.root)
}

func (m *EnvManager) venvPythonPath() string {
	if runtime.GOOS == "windows" {
		return filepath.Join(m.VenvDir(), "Scripts", "python.exe")
	}
	return filepath.Join(m.VenvDir(), "bin", "python")
}

func resolvedPyPIIndex(opts InstallOptions) string {
	if s := strings.TrimSpace(opts.PyPIIndex); s != "" {
		return s
	}
	if strings.EqualFold(strings.TrimSpace(opts.MirrorMode), "official") {
		return ""
	}
	return DefaultChinaPyPI
}

func resolvedHFEndpoint(opts InstallOptions) string {
	if s := strings.TrimSpace(opts.HFEndpoint); s != "" {
		return s
	}
	if strings.EqualFold(strings.TrimSpace(opts.MirrorMode), "official") {
		return ""
	}
	return DefaultChinaHFEndpoint
}

func (m *EnvManager) commandEnv(opts InstallOptions) []string {
	env := append([]string(nil), os.Environ()...)
	env = append(env,
		"XDG_CACHE_HOME="+m.CacheDir(),
		"UV_CACHE_DIR="+filepath.Join(m.CacheDir(), "uv"),
		"UV_PYTHON_INSTALL_DIR="+filepath.Join(m.root, "python"),
		"PYTHONUTF8=1",
		"NO_COLOR=1",
	)
	if hf := resolvedHFEndpoint(opts); hf != "" {
		env = append(env, "HF_ENDPOINT="+hf)
	}
	return env
}

// uvArchiveSpec returns the release asset name and URLs for the current OS/Arch.
func uvArchiveSpec(version string) (asset string, urls []string, err error) {
	if version == "" {
		version = DefaultUVVersion
	}
	var target string
	ext := ".tar.gz"
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "darwin/arm64":
		target = "aarch64-apple-darwin"
	case "darwin/amd64":
		target = "x86_64-apple-darwin"
	case "linux/amd64":
		target = "x86_64-unknown-linux-gnu"
	case "linux/arm64":
		target = "aarch64-unknown-linux-gnu"
	case "windows/amd64":
		target = "x86_64-pc-windows-msvc"
		ext = ".zip"
	case "windows/arm64":
		target = "aarch64-pc-windows-msvc"
		ext = ".zip"
	default:
		return "", nil, fmt.Errorf("pdf2zh: unsupported platform %s/%s for uv auto-download", runtime.GOOS, runtime.GOARCH)
	}
	asset = "uv-" + target + ext
	official := fmt.Sprintf("https://github.com/astral-sh/uv/releases/download/%s/%s", version, asset)
	return asset, []string{
		official,
		"https://ghfast.top/" + official,
	}, nil
}

func (m *EnvManager) downloadUV(ctx context.Context, opts InstallOptions) (string, error) {
	asset, urls, err := uvArchiveSpec(opts.UVVersion)
	if err != nil {
		return "", err
	}
	if strings.EqualFold(strings.TrimSpace(opts.MirrorMode), "china") && len(urls) > 1 {
		urls[0], urls[1] = urls[1], urls[0]
	}
	client := opts.HTTPClient
	if client == nil {
		client = m.httpClient
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Minute}
	}

	var data []byte
	var lastErr error
	for _, u := range urls {
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if reqErr != nil {
			lastErr = reqErr
			continue
		}
		resp, doErr := client.Do(req)
		if doErr != nil {
			lastErr = doErr
			continue
		}
		if resp.StatusCode != http.StatusOK {
			lastErr = fmt.Errorf("HTTP %d from %s", resp.StatusCode, u)
			_ = resp.Body.Close()
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 80<<20))
		_ = resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}
		data = body
		lastErr = nil
		break
	}
	if lastErr != nil || len(data) == 0 {
		return "", fmt.Errorf("pdf2zh: download uv (%s) failed: %w", asset, lastErr)
	}

	if err := os.MkdirAll(m.BinDir(), 0o755); err != nil {
		return "", err
	}
	target := m.managedUVPath()
	binName := exeName("uv")
	var binBytes []byte
	if strings.HasSuffix(asset, ".zip") {
		binBytes, err = extractFromZip(data, binName)
	} else {
		binBytes, err = extractFromTarGz(data, binName)
	}
	if err != nil {
		return "", fmt.Errorf("pdf2zh: extract uv binary: %w", err)
	}
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, binBytes, 0o755); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return target, nil
}

func extractFromTarGz(archive []byte, wantBase string) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if hdr.Typeflag == tar.TypeReg && filepath.Base(hdr.Name) == wantBase {
			return io.ReadAll(io.LimitReader(tr, 80<<20))
		}
	}
	return nil, fmt.Errorf("binary %q not found in tar.gz archive", wantBase)
}

func extractFromZip(archive []byte, wantBase string) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, err
	}
	for _, f := range zr.File {
		if filepath.Base(f.Name) == wantBase {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer rc.Close()
			return io.ReadAll(io.LimitReader(rc, 80<<20))
		}
	}
	return nil, fmt.Errorf("binary %q not found in zip archive", wantBase)
}

func dirSize(root string) int64 {
	var total int64
	_ = filepath.WalkDir(root, func(_ string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}

func truncateLine(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	rs := []rune(s)
	if len(rs) <= maxRunes {
		return s
	}
	return string(rs[:maxRunes-1]) + "…"
}
