package pdf2zh

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"
)

const (
	// WorkerArg is the hidden CLI entry flag for the isolated DocLayout-YOLO ONNX
	// child process (matching ADR-0007's crash & memory isolation boundary).
	WorkerArg = "__pdf2zh-worker"

	workerOpInit        byte = 1
	workerOpDetect      byte = 2
	workerOpPing        byte = 3
	workerOpDetectBatch byte = 4

	workerIdleTimeout = 30 * time.Second
	maxWorkerFrame    = 128 << 20 // 128 MiB cap for multi-page RGBA batch frames
)

var (
	workerCmdMu   sync.Mutex
	workerExePath string
	workerExeArgs []string
)

// SetWorkerCommand registers the executable and args used to spawn the isolated
// DocLayout-YOLO worker subprocess (typically os.Executable(), WorkerArg).
func SetWorkerCommand(exe string, args ...string) {
	workerCmdMu.Lock()
	workerExePath = exe
	workerExeArgs = append([]string(nil), args...)
	workerCmdMu.Unlock()
}

func getWorkerCommand() (string, []string) {
	workerCmdMu.Lock()
	defer workerCmdMu.Unlock()
	return workerExePath, append([]string(nil), workerExeArgs...)
}

type workerInitReq struct {
	RuntimePath string `json:"runtimePath"`
	ModelPath   string `json:"modelPath"`
	Threads     int    `json:"threads,omitempty"`
}

type workerResp struct {
	OK         bool          `json:"ok"`
	Error      string        `json:"error,omitempty"`
	Boxes      []LayoutBox   `json:"boxes,omitempty"`
	BatchBoxes [][]LayoutBox `json:"batchBoxes,omitempty"`
}

func writeFrame(w io.Writer, op byte, payload []byte) error {
	var hdr [5]byte
	hdr[0] = op
	binary.BigEndian.PutUint32(hdr[1:5], uint32(len(payload)))
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	if len(payload) > 0 {
		if _, err := w.Write(payload); err != nil {
			return err
		}
	}
	return nil
}

func readFrame(r io.Reader) (byte, []byte, error) {
	var hdr [5]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return 0, nil, err
	}
	op := hdr[0]
	n := binary.BigEndian.Uint32(hdr[1:5])
	if n > maxWorkerFrame {
		return 0, nil, fmt.Errorf("pdf2zh worker: frame too large (%d bytes)", n)
	}
	var payload []byte
	if n > 0 {
		payload = make([]byte, n)
		if _, err := io.ReadFull(r, payload); err != nil {
			return 0, nil, err
		}
	}
	return op, payload, nil
}

// RunWorkerMain runs inside the isolated `gotero __pdf2zh-worker` child process.
// It owns the native ONNX Runtime + DocLayout-YOLO session and exits cleanly
// after workerIdleTimeout of inactivity so 100% of native memory is reclaimed.
func RunWorkerMain() {
	// Redirect any stray library stdout logs to stderr so our binary protocol stays clean.
	protoOut := os.Stdout
	os.Stdout = os.Stderr

	in := bufio.NewReaderSize(os.Stdin, 256*1024)
	out := bufio.NewWriterSize(protoOut, 64*1024)

	var eng *DocLayoutEngine
	defer func() {
		if eng != nil {
			eng.Close()
		}
	}()

	// Idle watchdog timer: exits cleanly if parent goes quiet.
	idle := time.AfterFunc(workerIdleTimeout, func() {
		os.Exit(0)
	})
	defer idle.Stop()

	sendResp := func(resp workerResp) error {
		b, _ := json.Marshal(resp)
		if err := writeFrame(out, 0, b); err != nil {
			return err
		}
		return out.Flush()
	}

	for {
		op, payload, err := readFrame(in)
		if err != nil {
			return
		}
		idle.Reset(workerIdleTimeout)

		switch op {
		case workerOpPing:
			if sendResp(workerResp{OK: true}) != nil {
				return
			}
		case workerOpInit:
			var req workerInitReq
			if err := json.Unmarshal(payload, &req); err != nil {
				_ = sendResp(workerResp{Error: err.Error()})
				continue
			}
			if eng != nil {
				eng.Close()
				eng = nil
			}
			e, err := OpenDocLayoutEngine(req.RuntimePath, req.ModelPath, req.Threads)
			if err != nil {
				_ = sendResp(workerResp{Error: err.Error()})
				continue
			}
			eng = e
			if sendResp(workerResp{OK: true}) != nil {
				return
			}
		case workerOpDetect:
			if eng == nil {
				_ = sendResp(workerResp{Error: "worker not initialized"})
				continue
			}
			if len(payload) < 24 {
				_ = sendResp(workerResp{Error: "truncated detect frame"})
				continue
			}
			w := int(binary.BigEndian.Uint32(payload[0:4]))
			h := int(binary.BigEndian.Uint32(payload[4:8]))
			pageW := mathFloat64FromBits(binary.BigEndian.Uint64(payload[8:16]))
			pageH := mathFloat64FromBits(binary.BigEndian.Uint64(payload[16:24]))
			pix := payload[24:]
			if w <= 0 || h <= 0 || len(pix) < w*h*4 {
				_ = sendResp(workerResp{Error: "invalid image buffer"})
				continue
			}
			img := &image.RGBA{Pix: pix[:w*h*4], Stride: w * 4, Rect: image.Rect(0, 0, w, h)}
			boxes, err := eng.Detect(img, pageW, pageH)
			if err != nil {
				_ = sendResp(workerResp{Error: err.Error()})
				continue
			}
			if sendResp(workerResp{OK: true, Boxes: boxes}) != nil {
				return
			}
		case workerOpDetectBatch:
			if eng == nil {
				_ = sendResp(workerResp{Error: "worker not initialized"})
				continue
			}
			if len(payload) < 4 {
				_ = sendResp(workerResp{Error: "truncated batch frame"})
				continue
			}
			cnt := int(binary.BigEndian.Uint32(payload[0:4]))
			pos := 4
			imgs := make([]*image.RGBA, 0, cnt)
			pws := make([]float64, 0, cnt)
			phs := make([]float64, 0, cnt)
			valid := true
			for k := 0; k < cnt; k++ {
				if pos+24 > len(payload) {
					valid = false
					break
				}
				w := int(binary.BigEndian.Uint32(payload[pos : pos+4]))
				h := int(binary.BigEndian.Uint32(payload[pos+4 : pos+8]))
				pw := mathFloat64FromBits(binary.BigEndian.Uint64(payload[pos+8 : pos+16]))
				ph := mathFloat64FromBits(binary.BigEndian.Uint64(payload[pos+16 : pos+24]))
				pos += 24
				need := w * h * 4
				if w <= 0 || h <= 0 || pos+need > len(payload) {
					valid = false
					break
				}
				imgs = append(imgs, &image.RGBA{Pix: payload[pos : pos+need], Stride: w * 4, Rect: image.Rect(0, 0, w, h)})
				pws = append(pws, pw)
				phs = append(phs, ph)
				pos += need
			}
			if !valid {
				_ = sendResp(workerResp{Error: "malformed batch payload"})
				continue
			}
			allBoxes, err := eng.DetectBatch(imgs, pws, phs)
			if err != nil {
				_ = sendResp(workerResp{Error: err.Error()})
				continue
			}
			if sendResp(workerResp{OK: true, BatchBoxes: allBoxes}) != nil {
				return
			}
		default:
			_ = sendResp(workerResp{Error: fmt.Sprintf("unknown op %d", op)})
		}
	}
}

func mathFloat64Bits(f float64) uint64     { return *(*uint64)(unsafeFloat64Ptr(&f)) }
func mathFloat64FromBits(u uint64) float64 { return *(*float64)(unsafeUint64Ptr(&u)) }

// WorkerLayoutDetector runs DocLayout-YOLO ONNX inference in an isolated child
// process (gotero __pdf2zh-worker). If the worker crashes or exits on idle,
// it transparently respawns on the next page without ever crashing Gotero.
type WorkerLayoutDetector struct {
	mu          sync.Mutex
	runtimePath string
	modelPath   string
	cmd         *exec.Cmd
	stdin       io.WriteCloser
	stdout      *bufio.Reader
	fallback    *DocLayoutEngine
}

// NewWorkerLayoutDetector creates a crash-isolated LayoutDetector backed by
// `gotero __pdf2zh-worker` when registered, or falls back to in-process engine
// in unit tests where SetWorkerCommand has not been called.
func NewWorkerLayoutDetector(runtimePath, modelPath string) (*WorkerLayoutDetector, error) {
	if runtimePath == "" || modelPath == "" {
		return nil, errors.New("pdf2zh: runtime and model paths are required")
	}
	d := &WorkerLayoutDetector{
		runtimePath: runtimePath,
		modelPath:   modelPath,
	}
	exe, _ := getWorkerCommand()
	if exe == "" {
		// Fallback for unit-test binaries that don't invoke main().
		eng, err := OpenDocLayoutEngine(runtimePath, modelPath, 0)
		if err != nil {
			return nil, err
		}
		d.fallback = eng
		return d, nil
	}
	if err := d.ensureProcessLocked(); err != nil {
		return nil, err
	}
	return d, nil
}

func (d *WorkerLayoutDetector) ensureProcessLocked() error {
	if d.cmd != nil && d.cmd.Process != nil {
		return nil
	}
	exe, args := getWorkerCommand()
	if exe == "" {
		return errors.New("pdf2zh: worker command not registered")
	}
	cmd := exec.Command(exe, args...)
	cmd.Stderr = io.Discard
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return err
	}
	br := bufio.NewReaderSize(stdout, 64*1024)
	initBytes, _ := json.Marshal(workerInitReq{
		RuntimePath: d.runtimePath,
		ModelPath:   d.modelPath,
	})
	if err := writeFrame(stdin, workerOpInit, initBytes); err != nil {
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return err
	}
	_, respRaw, err := readFrame(br)
	if err != nil {
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return fmt.Errorf("pdf2zh: worker init read: %w", err)
	}
	var resp workerResp
	if err := json.Unmarshal(respRaw, &resp); err != nil || !resp.OK {
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if resp.Error != "" {
			return fmt.Errorf("pdf2zh: worker init: %s", resp.Error)
		}
		return fmt.Errorf("pdf2zh: worker init failed: %v", err)
	}
	d.cmd = cmd
	d.stdin = stdin
	d.stdout = br
	return nil
}

func (d *WorkerLayoutDetector) resetProcessLocked() {
	if d.stdin != nil {
		_ = d.stdin.Close()
		d.stdin = nil
	}
	if d.cmd != nil {
		if d.cmd.Process != nil {
			_ = d.cmd.Process.Kill()
		}
		_ = d.cmd.Wait()
		d.cmd = nil
	}
	d.stdout = nil
}

// Detect sends one page RGBA frame to the isolated worker subprocess and returns
// detected layout boxes. Automatically respawns once if the worker died/exited.
func (d *WorkerLayoutDetector) Detect(img *image.RGBA, pageW, pageH float64) ([]LayoutBox, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.fallback != nil {
		return d.fallback.Detect(img, pageW, pageH)
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, nil
	}
	payload := make([]byte, 24+w*h*4)
	binary.BigEndian.PutUint32(payload[0:4], uint32(w))
	binary.BigEndian.PutUint32(payload[4:8], uint32(h))
	binary.BigEndian.PutUint64(payload[8:16], mathFloat64Bits(pageW))
	binary.BigEndian.PutUint64(payload[16:24], mathFloat64Bits(pageH))
	for y := 0; y < h; y++ {
		srcOff := (y + b.Min.Y - img.Rect.Min.Y) * img.Stride
		copy(payload[24+y*w*4:24+(y+1)*w*4], img.Pix[srcOff:srcOff+w*4])
	}

	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if err := d.ensureProcessLocked(); err != nil {
			lastErr = err
			d.resetProcessLocked()
			continue
		}
		if err := writeFrame(d.stdin, workerOpDetect, payload); err != nil {
			lastErr = err
			d.resetProcessLocked()
			continue
		}
		_, respRaw, err := readFrame(d.stdout)
		if err != nil {
			lastErr = err
			d.resetProcessLocked()
			continue
		}
		var resp workerResp
		if err := json.Unmarshal(respRaw, &resp); err != nil {
			lastErr = err
			d.resetProcessLocked()
			continue
		}
		if !resp.OK {
			return nil, errors.New(resp.Error)
		}
		return resp.Boxes, nil
	}
	return nil, fmt.Errorf("pdf2zh: worker detect failed after respawn: %w", lastErr)
}

// DetectBatch sends multiple pages in one batch frame so the isolated worker
// runs concurrent OrtSession.Run calls across CPU/ANE cores in parallel.
func (d *WorkerLayoutDetector) DetectBatch(imgs []*image.RGBA, pageWs, pageHs []float64) ([][]LayoutBox, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.fallback != nil {
		return d.fallback.DetectBatch(imgs, pageWs, pageHs)
	}
	if len(imgs) == 0 {
		return nil, nil
	}
	total := 4
	for _, img := range imgs {
		b := img.Bounds()
		total += 24 + b.Dx()*b.Dy()*4
	}
	if total > maxWorkerFrame {
		// Chunk into smaller batches if document has dozens of pages.
		var combined [][]LayoutBox
		for i := 0; i < len(imgs); i += 4 {
			end := i + 4
			if end > len(imgs) {
				end = len(imgs)
			}
			d.mu.Unlock()
			sub, err := d.DetectBatch(imgs[i:end], pageWs[i:end], pageHs[i:end])
			d.mu.Lock()
			if err != nil {
				return nil, err
			}
			combined = append(combined, sub...)
		}
		return combined, nil
	}
	payload := make([]byte, total)
	binary.BigEndian.PutUint32(payload[0:4], uint32(len(imgs)))
	pos := 4
	for k, img := range imgs {
		b := img.Bounds()
		w, h := b.Dx(), b.Dy()
		binary.BigEndian.PutUint32(payload[pos:pos+4], uint32(w))
		binary.BigEndian.PutUint32(payload[pos+4:pos+8], uint32(h))
		binary.BigEndian.PutUint64(payload[pos+8:pos+16], mathFloat64Bits(pageWs[k]))
		binary.BigEndian.PutUint64(payload[pos+16:pos+24], mathFloat64Bits(pageHs[k]))
		pos += 24
		for y := 0; y < h; y++ {
			srcOff := (y + b.Min.Y - img.Rect.Min.Y) * img.Stride
			copy(payload[pos+y*w*4:pos+(y+1)*w*4], img.Pix[srcOff:srcOff+w*4])
		}
		pos += w * h * 4
	}

	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if err := d.ensureProcessLocked(); err != nil {
			lastErr = err
			d.resetProcessLocked()
			continue
		}
		if err := writeFrame(d.stdin, workerOpDetectBatch, payload); err != nil {
			lastErr = err
			d.resetProcessLocked()
			continue
		}
		_, respRaw, err := readFrame(d.stdout)
		if err != nil {
			lastErr = err
			d.resetProcessLocked()
			continue
		}
		var resp workerResp
		if err := json.Unmarshal(respRaw, &resp); err != nil {
			lastErr = err
			d.resetProcessLocked()
			continue
		}
		if !resp.OK {
			return nil, errors.New(resp.Error)
		}
		return resp.BatchBoxes, nil
	}
	return nil, fmt.Errorf("pdf2zh: worker batch detect failed after respawn: %w", lastErr)
}

// PID returns the active worker process ID (0 if not running), useful for chaos tests.
func (d *WorkerLayoutDetector) PID() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.cmd != nil && d.cmd.Process != nil {
		return d.cmd.Process.Pid
	}
	return 0
}

func (d *WorkerLayoutDetector) Close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.fallback != nil {
		d.fallback.Close()
		d.fallback = nil
	}
	d.resetProcessLocked()
}
