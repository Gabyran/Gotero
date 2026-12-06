package pdf2zh

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"gotero/internal/ocr/modelmgr"
)

// EnvStatus describes Gotero's pure-Go pdf2zh engine, DocLayout-YOLO ONNX model,
// ONNX Runtime availability, and optional read-only external BabelDOC detection.
type EnvStatus struct {
	ModelRoot        string               `json:"modelRoot"`
	GoEngineReady    bool                 `json:"goEngineReady"`
	LayoutModelReady bool                 `json:"layoutModelReady"`
	LayoutModelPath  string               `json:"layoutModelPath,omitempty"`
	LayoutModelState modelmgr.PackState   `json:"layoutModelState"`
	RuntimeReady     bool                 `json:"runtimeReady"`
	RuntimePath      string               `json:"runtimePath,omitempty"`
	ONNXActive       bool                 `json:"onnxActive"`
	BabelDOCReady    bool                 `json:"babeldocReady"`
	BabelDOCPath     string               `json:"babeldocPath,omitempty"`
}

// EnvManager manages the DocLayout-YOLO ONNX model via Gotero's modelmgr (zero uv,
// zero Python) and performs read-only detection of any user-installed BabelDOC CLI.
type EnvManager struct {
	dataDir    string
	layoutMgr  *modelmgr.Manager
	ocrMgr     *modelmgr.Manager
	lookPath   func(string) (string, error)
	customPath string
}

// NewEnvManager creates a pure-Go environment & ONNX model manager rooted under dataDir.
func NewEnvManager(dataDir string) *EnvManager {
	return &EnvManager{
		dataDir:   dataDir,
		layoutMgr: modelmgr.NewWithPacks(DefaultLayoutModelRoot(dataDir), DocLayoutPacks()),
		ocrMgr:    modelmgr.New(modelmgr.DefaultRoot(dataDir)),
		lookPath:  exec.LookPath,
	}
}

// SetCustomBabelDOCPath optionally points to a user-provided local babeldoc binary.
func (m *EnvManager) SetCustomBabelDOCPath(p string) {
	m.customPath = strings.TrimSpace(p)
}

func (m *EnvManager) ModelRoot() string { return m.layoutMgr.Root() }

func (m *EnvManager) LayoutModelManager() *modelmgr.Manager { return m.layoutMgr }
func (m *EnvManager) OCRModelManager() *modelmgr.Manager    { return m.ocrMgr }

func exeName(base string) string {
	if runtime.GOOS == "windows" {
		return base + ".exe"
	}
	return base
}

func fileExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir()
}

// DetectBabelDOC performs read-only detection of an already-installed external
// babeldoc binary (custom path or host PATH). Gotero never installs uv or Python.
func (m *EnvManager) DetectBabelDOC() string {
	if m.customPath != "" && fileExists(m.customPath) {
		return m.customPath
	}
	if m.lookPath != nil {
		if sys, err := m.lookPath("babeldoc"); err == nil && sys != "" {
			return sys
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		cand := filepath.Join(home, ".local", "bin", exeName("babeldoc"))
		if fileExists(cand) {
			return cand
		}
	}
	return ""
}

// ResolveRuntime returns the verified ONNX Runtime shared library path configured
// either on Gotero's OCR model manager or on the pdf2zh model manager.
func (m *EnvManager) ResolveRuntime() (string, bool) {
	if p, _, err := m.ocrMgr.ResolveRuntime(); err == nil && p != "" {
		return p, true
	}
	if p, _, err := m.layoutMgr.ResolveRuntime(); err == nil && p != "" {
		return p, true
	}
	return "", false
}

// Status reports current pure-Go, DocLayout-YOLO ONNX, ORT runtime, and external BabelDOC status.
func (m *EnvManager) Status() EnvStatus {
	st := EnvStatus{
		ModelRoot:     m.layoutMgr.Root(),
		GoEngineReady: true,
	}
	if ps, err := m.layoutMgr.Inspect(PackDocLayoutYOLO); err == nil {
		st.LayoutModelState = ps
		if ps.Status == modelmgr.StatusInstalled && ps.Files[docLayoutFileName] != "" {
			st.LayoutModelReady = true
			st.LayoutModelPath = ps.Files[docLayoutFileName]
		}
	}
	if rtPath, ok := m.ResolveRuntime(); ok {
		st.RuntimeReady = true
		st.RuntimePath = rtPath
	}
	st.ONNXActive = st.LayoutModelReady && st.RuntimeReady
	if bp := m.DetectBabelDOC(); bp != "" {
		st.BabelDOCReady = true
		st.BabelDOCPath = bp
	}
	return st
}

// DownloadLayoutModel downloads and SHA-256 verifies DocLayout-YOLO ONNX via modelmgr.
func (m *EnvManager) DownloadLayoutModel(ctx context.Context, opt modelmgr.DownloadOptions) (modelmgr.PackState, error) {
	return m.layoutMgr.Download(ctx, PackDocLayoutYOLO, opt)
}

// RemoveLayoutModel removes the downloaded DocLayout-YOLO ONNX model cleanly.
func (m *EnvManager) RemoveLayoutModel() error {
	return m.layoutMgr.Remove(PackDocLayoutYOLO)
}

func truncateLine(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	rs := []rune(s)
	if len(rs) <= maxRunes {
		return s
	}
	return string(rs[:maxRunes-1]) + "…"
}
