package onnx

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"os"
	"os/exec"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"gotero/internal/ocr"
	"gotero/internal/ocr/modelmgr"
)

const (
	// WorkerEngineFlag selects the ONNX Runtime engine inside `gotero __ocr-worker`.
	WorkerEngineFlag = "--engine=onnx"

	envWorkerRuntime    = "GOTERO_ONNX_RUNTIME"
	envWorkerRuntimeSHA = "GOTERO_ONNX_RUNTIME_SHA256"
	envWorkerDet        = "GOTERO_ONNX_DET"
	envWorkerRec        = "GOTERO_ONNX_REC"
	envWorkerDict       = "GOTERO_ONNX_DICT"
	envWorkerThreads    = "GOTERO_ONNX_THREADS"

	onnxIPCMagic uint32 = 0x474F4E58 // "GONX"
	onnxFmtRGBA  uint8  = 0
	onnxFmtEnc   uint8  = 1
	onnxRespOK   uint8  = 0
	onnxRespErr  uint8  = 1

	defaultWorkerIdleTimeout = 30 * time.Second
)

var (
	workerCmdMu   sync.RWMutex
	workerCmdExe  string
	workerCmdArgs []string
)

// SetWorkerCommand configures the executable and base args (typically
// `exe, "__ocr-worker"`) used to spawn the isolated ONNX worker subprocess.
func SetWorkerCommand(exe string, args ...string) {
	workerCmdMu.Lock()
	workerCmdExe = exe
	workerCmdArgs = append([]string(nil), args...)
	workerCmdMu.Unlock()
}

func getWorkerCommand() (string, []string) {
	workerCmdMu.RLock()
	exe := workerCmdExe
	args := workerCmdArgs
	workerCmdMu.RUnlock()
	return exe, args
}

// Register wires the ONNX Runtime backend into internal/ocr so EngineAuto /
// EngineONNX work seamlessly across macOS, Windows, and Linux.
func Register() {
	ocr.RegisterONNXBackend(
		func(modelRoot string) bool {
			if modelRoot == "" {
				return false
			}
			mgr := modelmgr.New(modelRoot)
			_, err := mgr.ResolveActive(nil)
			return err == nil
		},
		func(modelRoot string, languages []string, opt ocr.PoolOptions) (ocr.Backend, error) {
			if modelRoot == "" {
				return nil, errors.New("onnx: model root directory is empty")
			}
			mgr := modelmgr.New(modelRoot)
			active, err := mgr.ResolveActive(languages)
			if err != nil {
				return nil, err
			}
			return OpenSubprocessPool(active, opt)
		},
	)
}

// SubprocessPool runs ONNX Runtime inference inside an isolated
// `gotero __ocr-worker --engine=onnx` child process (crash-isolated; exits
// automatically when idle or closed to return 100% of model + runtime RAM to OS,
// and transparently respawns if a new request arrives).
type SubprocessPool struct {
	mu          sync.Mutex
	active      modelmgr.ActiveModel
	threads     int
	idleTimeout time.Duration
	idleTimer   *time.Timer

	cmd    *exec.Cmd
	in     io.WriteCloser
	out    *bufio.Reader
	outRaw io.ReadCloser
	inProc *Engine

	dead    atomic.Bool
	closed  bool
	closeM  sync.Once
	workers int
}

func OpenSubprocessPool(active modelmgr.ActiveModel, opt ocr.PoolOptions) (*SubprocessPool, error) {
	// Strict ADR-0006 §3.4 security invariant: executable runtime library MUST
	// have a non-empty pinned SHA-256 and pass full streaming verification.
	if active.RuntimeSHA256 == "" {
		return nil, errors.New("onnx: runtime library requires a pinned sha256")
	}
	ok, err := modelmgr.VerifyExecutable(active.RuntimePath, active.RuntimeSHA256)
	if err != nil {
		return nil, fmt.Errorf("onnx: verify runtime: %w", err)
	}
	if !ok {
		return nil, fmt.Errorf("onnx: runtime %s failed sha256 check", active.RuntimePath)
	}

	threads := runtime.NumCPU()
	if threads > 4 {
		threads = 4
	}
	if threads < 1 {
		threads = 1
	}

	p := &SubprocessPool{
		active:      active,
		threads:     threads,
		idleTimeout: defaultWorkerIdleTimeout,
		workers:     1,
	}

	exe, _ := getWorkerCommand()
	if exe == "" {
		eng, err := OpenEngine(EngineOptions{
			RuntimePath: active.RuntimePath,
			DetPath:     active.DetPath,
			RecPath:     active.RecPath,
			DictPath:    active.DictPath,
			Threads:     threads,
		})
		if err != nil {
			return nil, err
		}
		p.inProc = eng
		return p, nil
	}

	if err := p.spawnLocked(); err != nil {
		return nil, err
	}
	p.resetIdleTimerLocked()
	return p, nil
}

func (p *SubprocessPool) spawnLocked() error {
	p.killChildLocked()

	exe, baseArgs := getWorkerCommand()
	if exe == "" {
		return errors.New("onnx: worker executable not configured")
	}
	args := append(append([]string(nil), baseArgs...), WorkerEngineFlag)
	cmd := exec.Command(exe, args...)
	cmd.Env = append(os.Environ(),
		envWorkerRuntime+"="+p.active.RuntimePath,
		envWorkerRuntimeSHA+"="+p.active.RuntimeSHA256,
		envWorkerDet+"="+p.active.DetPath,
		envWorkerRec+"="+p.active.RecPath,
		envWorkerDict+"="+p.active.DictPath,
		fmt.Sprintf("%s=%d", envWorkerThreads, p.threads),
	)
	cmd.Stderr = io.Discard

	inPipe, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	outPipe, err := cmd.StdoutPipe()
	if err != nil {
		_ = inPipe.Close()
		return err
	}
	if err := cmd.Start(); err != nil {
		_ = inPipe.Close()
		_ = outPipe.Close()
		return err
	}

	outReader := bufio.NewReaderSize(outPipe, 64<<10)
	// Explicit startup handshake so runtime verification or model load errors
	// surface immediately with exact diagnostics instead of "EOF" (P1-7).
	if _, err := readONNXResp(outReader); err != nil {
		_ = inPipe.Close()
		_ = outPipe.Close()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
		return fmt.Errorf("onnx: worker startup failed: %w", err)
	}

	p.cmd = cmd
	p.in = inPipe
	p.out = outReader
	p.outRaw = outPipe
	p.dead.Store(false)
	return nil
}

func (p *SubprocessPool) killChildLocked() {
	if p.idleTimer != nil {
		p.idleTimer.Stop()
		p.idleTimer = nil
	}
	p.dead.Store(true)
	if p.in != nil {
		_ = p.in.Close()
		p.in = nil
	}
	if p.outRaw != nil {
		_ = p.outRaw.Close()
		p.outRaw = nil
	}
	p.out = nil
	if p.cmd != nil {
		if p.cmd.Process != nil {
			_ = p.cmd.Process.Kill()
		}
		_ = p.cmd.Wait()
		p.cmd = nil
	}
}

func (p *SubprocessPool) resetIdleTimerLocked() {
	if p.idleTimeout <= 0 || p.closed || p.cmd == nil {
		return
	}
	if p.idleTimer != nil {
		p.idleTimer.Reset(p.idleTimeout)
		return
	}
	p.idleTimer = time.AfterFunc(p.idleTimeout, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if !p.closed && p.cmd != nil {
			p.killChildLocked()
		}
	})
}

func (p *SubprocessPool) Workers() int { return p.workers }

func (p *SubprocessPool) Close() error {
	p.closeM.Do(func() {
		p.mu.Lock()
		p.closed = true
		if p.inProc != nil {
			p.inProc.Close()
			p.inProc = nil
		}
		p.killChildLocked()
		p.mu.Unlock()
	})
	return nil
}

func (p *SubprocessPool) Recognize(ctx context.Context, img *image.RGBA, opt ocr.Options) ([]ocr.Line, error) {
	if ctx != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if img == nil || img.Rect.Empty() {
		return nil, errors.New("onnx: empty image")
	}
	if p.inProc != nil {
		return p.inProc.Recognize(ctx, img)
	}

	w, h := img.Rect.Dx(), img.Rect.Dy()
	stride := w * 4
	var pix []byte
	if img.Rect.Min.X == 0 && img.Rect.Min.Y == 0 && img.Stride == stride {
		pix = img.Pix[:h*stride]
	} else {
		pix = make([]byte, h*stride)
		for y := 0; y < h; y++ {
			off := img.PixOffset(img.Rect.Min.X, img.Rect.Min.Y+y)
			copy(pix[y*stride:(y+1)*stride], img.Pix[off:off+stride])
		}
	}

	lines, err := p.roundTrip(ctx, onnxFmtRGBA, w, h, pix)
	if err != nil {
		return nil, err
	}
	if off := img.Rect.Min; off != (image.Point{}) {
		for i := range lines {
			lines[i].Bounds = lines[i].Bounds.Add(off)
			for j := range lines[i].Words {
				lines[i].Words[j].Bounds = lines[i].Words[j].Bounds.Add(off)
			}
		}
	}
	return lines, nil
}

func (p *SubprocessPool) RecognizeEncoded(ctx context.Context, data []byte, imgW, imgH int, opt ocr.Options) ([]ocr.Line, error) {
	if ctx != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if len(data) == 0 || imgW <= 0 || imgH <= 0 {
		return nil, errors.New("onnx: empty image")
	}
	if p.inProc != nil {
		img, err := ocr.DecodeImageBounded(data, ocr.DefaultMaxEncodedPixels)
		if err != nil {
			return nil, err
		}
		return p.inProc.Recognize(ctx, img)
	}
	return p.roundTrip(ctx, onnxFmtEnc, imgW, imgH, data)
}

func (p *SubprocessPool) roundTrip(ctx context.Context, format uint8, w, h int, payload []byte) ([]ocr.Line, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil, errors.New("onnx: worker closed")
	}
	if p.idleTimer != nil {
		p.idleTimer.Stop()
	}

	for attempt := 0; attempt < 2; attempt++ {
		if p.cmd == nil || p.dead.Load() {
			if err := p.spawnLocked(); err != nil {
				return nil, err
			}
		}

		cmd := p.cmd
		var stop func() bool
		if ctx != nil {
			stop = context.AfterFunc(ctx, func() {
				p.dead.Store(true)
				if cmd != nil && cmd.Process != nil {
					_ = cmd.Process.Kill()
				}
			})
		}

		var hdr [17]byte
		binary.LittleEndian.PutUint32(hdr[0:4], onnxIPCMagic)
		hdr[4] = format
		binary.LittleEndian.PutUint32(hdr[5:9], uint32(w))
		binary.LittleEndian.PutUint32(hdr[9:13], uint32(h))
		binary.LittleEndian.PutUint32(hdr[13:17], uint32(len(payload)))

		_, err := p.in.Write(hdr[:])
		if err == nil {
			_, err = p.in.Write(payload)
		}
		var lines []ocr.Line
		if err == nil {
			lines, err = readONNXResp(p.out)
		}
		if stop != nil {
			stop()
		}

		if err == nil {
			p.resetIdleTimerLocked()
			return lines, nil
		}
		if ctx != nil && ctx.Err() != nil {
			p.killChildLocked()
			return nil, ctx.Err()
		}
		var appErr *onnxAppError
		if errors.As(err, &appErr) {
			p.resetIdleTimerLocked()
			return nil, err
		}
		// Child crashed or exited unexpectedly: tear down and retry once with a fresh worker.
		p.killChildLocked()
		if attempt == 1 {
			return nil, err
		}
	}
	return nil, errors.New("onnx: worker failed")
}

// RunWorkerMain executes the headless ONNX Runtime OCR worker loop inside
// `gotero __ocr-worker --engine=onnx`.
func RunWorkerMain() {
	ipcOut, cleanup := isolateIPCStdout()
	defer cleanup()

	rtPath := os.Getenv(envWorkerRuntime)
	rtSHA := os.Getenv(envWorkerRuntimeSHA)
	detPath := os.Getenv(envWorkerDet)
	recPath := os.Getenv(envWorkerRec)
	dictPath := os.Getenv(envWorkerDict)
	threads := 0
	if s := os.Getenv(envWorkerThreads); s != "" {
		_, _ = fmt.Sscanf(s, "%d", &threads)
	}

	// Strict ADR-0006 §3.4: never load an unverified runtime library.
	if rtSHA == "" {
		_ = writeONNXResp(ipcOut, nil, errors.New("onnx: missing pinned runtime sha256"))
		return
	}
	ok, verr := modelmgr.VerifyExecutable(rtPath, rtSHA)
	if verr != nil {
		_ = writeONNXResp(ipcOut, nil, fmt.Errorf("onnx: verify runtime: %w", verr))
		return
	}
	if !ok {
		_ = writeONNXResp(ipcOut, nil, fmt.Errorf("onnx: runtime %s failed sha256 verification", rtPath))
		return
	}

	eng, err := OpenEngine(EngineOptions{
		RuntimePath: rtPath,
		DetPath:     detPath,
		RecPath:     recPath,
		DictPath:    dictPath,
		Threads:     threads,
	})
	if err != nil {
		_ = writeONNXResp(ipcOut, nil, err)
		return
	}
	defer eng.Close()

	// Send OK startup handshake to parent.
	if err := writeONNXResp(ipcOut, nil, nil); err != nil {
		return
	}

	in := bufio.NewReaderSize(os.Stdin, 256<<10)
	var hdr [17]byte
	var buf []byte
	bg := context.Background()

	for {
		if _, err := io.ReadFull(in, hdr[:]); err != nil {
			return
		}
		if binary.LittleEndian.Uint32(hdr[0:4]) != onnxIPCMagic {
			return
		}
		format := hdr[4]
		w := int(binary.LittleEndian.Uint32(hdr[5:9]))
		h := int(binary.LittleEndian.Uint32(hdr[9:13]))
		dataLen := int(binary.LittleEndian.Uint32(hdr[13:17]))
		if dataLen <= 0 || dataLen > 256<<20 {
			_ = writeONNXResp(ipcOut, nil, errors.New("onnx: invalid payload size"))
			return
		}
		if cap(buf) < dataLen {
			buf = make([]byte, dataLen)
		}
		buf = buf[:dataLen]
		if _, err := io.ReadFull(in, buf); err != nil {
			return
		}

		var img *image.RGBA
		switch format {
		case onnxFmtRGBA:
			if w <= 0 || h <= 0 || dataLen < w*h*4 {
				_ = writeONNXResp(ipcOut, nil, errors.New("onnx: invalid rgba dimensions"))
				continue
			}
			img = &image.RGBA{Pix: buf, Stride: w * 4, Rect: image.Rect(0, 0, w, h)}
		case onnxFmtEnc:
			img, err = ocr.DecodeImageBounded(buf, ocr.DefaultMaxEncodedPixels)
			if err != nil {
				_ = writeONNXResp(ipcOut, nil, err)
				continue
			}
		default:
			_ = writeONNXResp(ipcOut, nil, fmt.Errorf("onnx: unknown format %d", format))
			continue
		}

		lines, rerr := eng.Recognize(bg, img)
		if werr := writeONNXResp(ipcOut, lines, rerr); werr != nil {
			return
		}
	}
}

type onnxAppError struct{ msg string }

func (e *onnxAppError) Error() string { return e.msg }

func writeONNXResp(w io.Writer, lines []ocr.Line, respErr error) error {
	if respErr != nil {
		msg := respErr.Error()
		buf := make([]byte, 1+4+len(msg))
		buf[0] = onnxRespErr
		binary.LittleEndian.PutUint32(buf[1:5], uint32(len(msg)))
		copy(buf[5:], msg)
		_, err := w.Write(buf)
		return err
	}
	size := 1 + 4
	for _, l := range lines {
		size += 4 + len(l.Text) + 4 + 16 + 4
		for _, wd := range l.Words {
			size += 4 + len(wd.Text) + 16
		}
	}
	buf := make([]byte, size)
	buf[0] = onnxRespOK
	binary.LittleEndian.PutUint32(buf[1:5], uint32(len(lines)))
	off := 5
	for _, l := range lines {
		binary.LittleEndian.PutUint32(buf[off:off+4], uint32(len(l.Text)))
		off += 4
		copy(buf[off:], l.Text)
		off += len(l.Text)
		binary.LittleEndian.PutUint32(buf[off:off+4], math.Float32bits(l.Confidence))
		off += 4
		putRect32(buf[off:off+16], l.Bounds)
		off += 16
		binary.LittleEndian.PutUint32(buf[off:off+4], uint32(len(l.Words)))
		off += 4
		for _, wd := range l.Words {
			binary.LittleEndian.PutUint32(buf[off:off+4], uint32(len(wd.Text)))
			off += 4
			copy(buf[off:], wd.Text)
			off += len(wd.Text)
			putRect32(buf[off:off+16], wd.Bounds)
			off += 16
		}
	}
	_, err := w.Write(buf)
	return err
}

func readONNXResp(r io.Reader) ([]ocr.Line, error) {
	var hdr [5]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	count := binary.LittleEndian.Uint32(hdr[1:5])
	if hdr[0] == onnxRespErr {
		if count > 1<<20 {
			return nil, errors.New("onnx: error message too large")
		}
		msg := make([]byte, count)
		if _, err := io.ReadFull(r, msg); err != nil {
			return nil, err
		}
		return nil, &onnxAppError{msg: string(msg)}
	}
	if hdr[0] != onnxRespOK {
		return nil, fmt.Errorf("onnx: invalid response status %d", hdr[0])
	}
	if count > 1<<20 {
		return nil, errors.New("onnx: too many lines in worker response")
	}
	lines := make([]ocr.Line, count)
	var scratch [24]byte
	for i := uint32(0); i < count; i++ {
		if _, err := io.ReadFull(r, scratch[:4]); err != nil {
			return nil, err
		}
		tlen := binary.LittleEndian.Uint32(scratch[:4])
		if tlen > 1<<20 {
			return nil, errors.New("onnx: line text too large")
		}
		tb := make([]byte, tlen)
		if _, err := io.ReadFull(r, tb); err != nil {
			return nil, err
		}
		if _, err := io.ReadFull(r, scratch[:24]); err != nil {
			return nil, err
		}
		conf := math.Float32frombits(binary.LittleEndian.Uint32(scratch[0:4]))
		bounds := getRect32(scratch[4:20])
		wcount := binary.LittleEndian.Uint32(scratch[20:24])
		if wcount > 1<<20 {
			return nil, errors.New("onnx: too many words in worker response")
		}
		var words []ocr.Word
		if wcount > 0 {
			words = make([]ocr.Word, wcount)
			for j := uint32(0); j < wcount; j++ {
				if _, err := io.ReadFull(r, scratch[:4]); err != nil {
					return nil, err
				}
				wlen := binary.LittleEndian.Uint32(scratch[:4])
				if wlen > 1<<20 {
					return nil, errors.New("onnx: word text too large")
				}
				wb := make([]byte, wlen)
				if _, err := io.ReadFull(r, wb); err != nil {
					return nil, err
				}
				if _, err := io.ReadFull(r, scratch[:16]); err != nil {
					return nil, err
				}
				words[j] = ocr.Word{Text: string(wb), Bounds: getRect32(scratch[:16])}
			}
		}
		lines[i] = ocr.Line{Text: string(tb), Confidence: conf, Bounds: bounds, Words: words}
	}
	return lines, nil
}

func putRect32(b []byte, r image.Rectangle) {
	binary.LittleEndian.PutUint32(b[0:4], uint32(int32(r.Min.X)))
	binary.LittleEndian.PutUint32(b[4:8], uint32(int32(r.Min.Y)))
	binary.LittleEndian.PutUint32(b[8:12], uint32(int32(r.Max.X)))
	binary.LittleEndian.PutUint32(b[12:16], uint32(int32(r.Max.Y)))
}

func getRect32(b []byte) image.Rectangle {
	return image.Rect(
		int(int32(binary.LittleEndian.Uint32(b[0:4]))),
		int(int32(binary.LittleEndian.Uint32(b[4:8]))),
		int(int32(binary.LittleEndian.Uint32(b[8:12]))),
		int(int32(binary.LittleEndian.Uint32(b[12:16]))),
	)
}
