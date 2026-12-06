package pdf2zh

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"gotero/internal/ocr/modelmgr"
)

func unsafeFloat64Ptr(f *float64) unsafe.Pointer { return unsafe.Pointer(f) }
func unsafeUint64Ptr(u *uint64) unsafe.Pointer   { return unsafe.Pointer(u) }

// ortWheelSpec pins official ONNX Runtime 1.20.1 prebuilt dynamic libraries
// distributed inside standard zip archives (no Python needed; extracted purely
// via Go archive/zip and verified with SHA-256).
type ortWheelSpec struct {
	SHA256      string
	Bytes       int64
	URLs        []string
	LibFileHint string // substring matching the target shared library inside zip
}

func currentORTWheelSpec() (ortWheelSpec, error) {
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "darwin/arm64", "darwin/amd64":
		return ortWheelSpec{
			SHA256: "22b0655e2bf4f2161d52706e31f517a0e54939dc393e92577df51808a7edc8c9",
			Bytes:  31007580,
			URLs: []string{
				"https://mirrors.tuna.tsinghua.edu.cn/pypi/web/packages/e5/39/9335e0874f68f7d27103cbffc0e235e32e26759202df6085716375c078bb/onnxruntime-1.20.1-cp312-cp312-macosx_13_0_universal2.whl",
				"https://files.pythonhosted.org/packages/e5/39/9335e0874f68f7d27103cbffc0e235e32e26759202df6085716375c078bb/onnxruntime-1.20.1-cp312-cp312-macosx_13_0_universal2.whl",
			},
			LibFileHint: "libonnxruntime.1.20.1.dylib",
		}, nil
	case "linux/amd64":
		return ortWheelSpec{
			SHA256: "bb71a814f66517a65628c9e4a2bb530a6edd2cd5d87ffa0af0f6f773a027d99e",
			Bytes:  13333903,
			URLs: []string{
				"https://mirrors.tuna.tsinghua.edu.cn/pypi/web/packages/47/42/2f71f5680834688a9c81becbe5c5bb996fd33eaed5c66ae0606c3b1d6a02/onnxruntime-1.20.1-cp312-cp312-manylinux_2_27_x86_64.manylinux_2_28_x86_64.whl",
				"https://files.pythonhosted.org/packages/47/42/2f71f5680834688a9c81becbe5c5bb996fd33eaed5c66ae0606c3b1d6a02/onnxruntime-1.20.1-cp312-cp312-manylinux_2_27_x86_64.manylinux_2_28_x86_64.whl",
			},
			LibFileHint: "libonnxruntime.so.1.20.1",
		}, nil
	case "linux/arm64":
		return ortWheelSpec{
			SHA256: "f1f56e898815963d6dc4ee1c35fc6c36506466eff6d16f3cb9848cea4e8c8172",
			Bytes:  11952833,
			URLs: []string{
				"https://mirrors.tuna.tsinghua.edu.cn/pypi/web/packages/c5/9d/a42a84e10f1744dd27c6f2f9280cc3fb98f869dd19b7cd042e391ee2ab61/onnxruntime-1.20.1-cp312-cp312-manylinux_2_27_aarch64.manylinux_2_28_aarch64.whl",
				"https://files.pythonhosted.org/packages/c5/9d/a42a84e10f1744dd27c6f2f9280cc3fb98f869dd19b7cd042e391ee2ab61/onnxruntime-1.20.1-cp312-cp312-manylinux_2_27_aarch64.manylinux_2_28_aarch64.whl",
			},
			LibFileHint: "libonnxruntime.so.1.20.1",
		}, nil
	case "windows/amd64":
		return ortWheelSpec{
			SHA256: "19c2d843eb074f385e8bbb753a40df780511061a63f9def1b216bf53860223fb",
			Bytes:  11331482,
			URLs: []string{
				"https://mirrors.tuna.tsinghua.edu.cn/pypi/web/packages/dd/80/76979e0b744307d488c79e41051117634b956612cc731f1028eb17ee7294/onnxruntime-1.20.1-cp312-cp312-win_amd64.whl",
				"https://files.pythonhosted.org/packages/dd/80/76979e0b744307d488c79e41051117634b956612cc731f1028eb17ee7294/onnxruntime-1.20.1-cp312-cp312-win_amd64.whl",
			},
			LibFileHint: "onnxruntime.dll",
		}, nil
	default:
		return ortWheelSpec{}, fmt.Errorf("pdf2zh: unsupported platform %s/%s for ONNX Runtime auto-download", runtime.GOOS, runtime.GOARCH)
	}
}

// DownloadRuntime downloads the verified ONNX Runtime shared library for the current
// OS/Arch purely in Go (archive/zip + SHA-256 verification), installs it into Gotero's
// shared OCR/pdf2zh runtime directory, and pins its SHA-256 into modelmgr config.
func (m *EnvManager) DownloadRuntime(ctx context.Context, client *http.Client, onProgress func(done, total int64)) (string, error) {
	if p, ok := m.ResolveRuntime(); ok {
		return p, nil
	}
	spec, err := currentORTWheelSpec()
	if err != nil {
		return "", err
	}
	return m.downloadRuntimeFromSpec(ctx, spec, client, onProgress)
}

func (m *EnvManager) downloadRuntimeFromSpec(ctx context.Context, spec ortWheelSpec, client *http.Client, onProgress func(done, total int64)) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Minute}
	}
	var archive []byte
	var lastErr error
	for _, u := range spec.URLs {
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
		total := resp.ContentLength
		if total <= 0 {
			total = spec.Bytes
		}
		var buf bytes.Buffer
		if total > 0 && total < 100<<20 {
			buf.Grow(int(total))
		}
		tmp := make([]byte, 64*1024)
		var done int64
		var readErr error
		for {
			n, rErr := resp.Body.Read(tmp)
			if n > 0 {
				buf.Write(tmp[:n])
				done += int64(n)
				if onProgress != nil {
					onProgress(done, total)
				}
			}
			if rErr == io.EOF {
				break
			}
			if rErr != nil {
				readErr = rErr
				break
			}
		}
		_ = resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}
		got := sha256.Sum256(buf.Bytes())
		gotHex := hex.EncodeToString(got[:])
		if !strings.EqualFold(gotHex, spec.SHA256) {
			lastErr = fmt.Errorf("sha256 mismatch from %s: got %s, want %s", u, gotHex, spec.SHA256)
			continue
		}
		archive = buf.Bytes()
		lastErr = nil
		break
	}
	if lastErr != nil || len(archive) == 0 {
		return "", fmt.Errorf("pdf2zh: download ONNX Runtime failed: %w", lastErr)
	}

	// Extract the shared library from the verified zip archive purely in Go.
	libBytes, libName, err := extractSharedLibFromZip(archive, spec.LibFileHint)
	if err != nil {
		return "", fmt.Errorf("pdf2zh: extract ONNX Runtime: %w", err)
	}

	rtDir := filepath.Join(m.ocrMgr.Root(), "runtime")
	if err := os.MkdirAll(rtDir, 0o755); err != nil {
		return "", err
	}
	destPath := filepath.Join(rtDir, libName)
	tmpPath := destPath + ".tmp"
	if err := os.WriteFile(tmpPath, libBytes, 0o755); err != nil {
		return "", err
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}

	// Pin the extracted shared library SHA-256 into Gotero's shared OCR/pdf2zh modelmgr config.
	libSum := sha256.Sum256(libBytes)
	libSHA := hex.EncodeToString(libSum[:])
	cfg, _ := m.ocrMgr.LoadConfig()
	cfg.RuntimePath = destPath
	cfg.RuntimeSHA256 = libSHA
	if err := m.ocrMgr.SaveConfig(cfg); err != nil {
		return "", fmt.Errorf("pdf2zh: save runtime config: %w", err)
	}
	return destPath, nil
}

func extractSharedLibFromZip(archive []byte, hint string) ([]byte, string, error) {
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, "", err
	}
	var best *zip.File
	for _, f := range zr.File {
		base := filepath.Base(f.Name)
		if base == hint {
			best = f
			break
		}
		low := strings.ToLower(base)
		if strings.Contains(low, "onnxruntime") &&
			(strings.HasSuffix(low, ".dylib") || strings.Contains(low, ".so") || strings.HasSuffix(low, ".dll")) &&
			!strings.Contains(low, "providers") && !strings.Contains(low, "pybind") {
			if best == nil || f.UncompressedSize64 > best.UncompressedSize64 {
				best = f
			}
		}
	}
	if best == nil {
		return nil, "", fmt.Errorf("shared library matching %q not found in archive", hint)
	}
	rc, err := best.Open()
	if err != nil {
		return nil, "", err
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, 128<<20))
	if err != nil {
		return nil, "", err
	}
	return data, filepath.Base(best.Name), nil
}

// EnsureAllReady downloads BOTH the platform ONNX Runtime shared library AND the
// DocLayout-YOLO ONNX model in one single step (true out-of-the-box, zero Python/uv).
func (m *EnvManager) EnsureAllReady(ctx context.Context, opt modelmgr.DownloadOptions, onStage func(stage string, done, total int64)) (EnvStatus, error) {
	if _, ok := m.ResolveRuntime(); !ok {
		if onStage != nil {
			onStage("runtime", 0, 1)
		}
		if _, err := m.DownloadRuntime(ctx, opt.Client, func(done, total int64) {
			if onStage != nil {
				onStage("runtime", done, total)
			}
		}); err != nil {
			return m.Status(), err
		}
	}
	if !m.Status().LayoutModelReady {
		if onStage != nil {
			onStage("model", 0, docLayoutBytes)
		}
		dlOpt := opt
		dlOpt.Progress = func(p modelmgr.Progress) {
			if opt.Progress != nil {
				opt.Progress(p)
			}
			if onStage != nil {
				onStage("model", p.Downloaded, p.Total)
			}
		}
		if _, err := m.DownloadLayoutModel(ctx, dlOpt); err != nil {
			return m.Status(), err
		}
	}
	return m.Status(), nil
}
