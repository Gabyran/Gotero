//go:build darwin

package ocr

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"

	"golang.org/x/sys/unix"
)

const (
	workerDeviceEnv    = "GOTERO_OCR_DEVICE"
	initialShmSize     = 4 << 20  // 4 MiB
	maxRetainedShmSize = 16 << 20 // 16 MiB; advise kernel to reclaim above this
	maxAccurateProcs   = 4        // Empirical Apple Silicon sweet spot for Accurate (fastest + <1 GB RSS on 100p soak)
	maxFastProcs       = 6        // Empirical sweet spot for Fast (~80 MB/worker, ~47 pages/s)
	maxJobsPerWorker   = 100      // Recycle Vision workers on long books to cap CoreML/Espresso cache growth
	accurateWorkerMem  = 260 << 20
	fastWorkerMem      = 100 << 20
)

var (
	workerCmdMu   sync.RWMutex
	workerCmdExe  string
	workerCmdArgs []string
)

// SetWorkerCommand configures the executable and arguments used to launch
// headless OCR worker subprocesses. Passing an empty exe disables subprocess
// pooling and falls back to in-process recognition.
func SetWorkerCommand(exe string, args ...string) {
	workerCmdMu.Lock()
	workerCmdExe = exe
	if len(args) > 0 {
		workerCmdArgs = append([]string(nil), args...)
	} else {
		workerCmdArgs = nil
	}
	workerCmdMu.Unlock()
}

func getWorkerCommand() (string, []string) {
	workerCmdMu.RLock()
	exe := workerCmdExe
	args := workerCmdArgs
	workerCmdMu.RUnlock()
	return exe, args
}

// DefaultPoolWorkers returns the recommended concurrent worker count for the
// current machine, balancing throughput against physical memory pressure.
func DefaultPoolWorkers(level Level) int {
	maxProcs := maxAccurateProcs
	perWorker := uint64(accurateWorkerMem)
	if level == LevelFast {
		maxProcs = maxFastProcs
		perWorker = fastWorkerMem
	}
	n := runtime.NumCPU()
	if n > maxProcs {
		n = maxProcs
	}
	if memBytes, err := unix.SysctlUint64("hw.memsize"); err == nil && memBytes > 0 {
		// Keep worker subprocess RSS within ~8% of physical RAM.
		budget := memBytes * 8 / 100
		memCap := int(budget / perWorker)
		if memCap < 1 {
			memCap = 1
		}
		if n > memCap {
			n = memCap
		}
	}
	if n < 1 {
		n = 1
	}
	return n
}

func defaultPoolWorkers(level Level) int {
	return DefaultPoolWorkers(level)
}

func hybridDeviceIndex(workerIdx, totalWorkers int) int {
	if totalWorkers <= 1 {
		return -1
	}
	if totalWorkers == 2 {
		return workerIdx // 0=ANE, 1=GPU
	}
	if totalWorkers == 3 {
		return workerIdx // 0=ANE, 1=GPU, 2=CPU
	}
	switch {
	case workerIdx < 2:
		return 0 // ANE
	case workerIdx < 4:
		return 1 // GPU
	default:
		return 2 // CPU
	}
}

// Pool runs OCR requests concurrently across persistent worker subprocesses on
// macOS (bypassing Vision.framework's per-process serialization lock) or falls
// back to in-process recognition when single-worker or unconfigured.
type Pool struct {
	level   Level
	workers []*procWorker
	free    chan *procWorker
	done    chan struct{}
	allDead chan struct{}

	mu         sync.Mutex
	closed     bool
	allDeadSet bool
}

type procWorker struct {
	cmd    *exec.Cmd
	in     io.WriteCloser
	out    *bufio.Reader
	outRaw io.ReadCloser

	shmFile *os.File
	shm     []byte
	shmSize int64

	devIdx int
	jobs   int
	dead   atomic.Bool
	closeM sync.Once
}

var errPoolExhausted = errors.New("ocr: all worker subprocesses exited")

func NewPool(opt PoolOptions) (*Pool, error) {
	if err := load(); err != nil {
		return nil, err
	}
	n := opt.Workers
	if n <= 0 {
		n = defaultPoolWorkers(opt.Level)
	}
	p := &Pool{
		level:   opt.Level,
		done:    make(chan struct{}),
		allDead: make(chan struct{}),
	}
	exe, args := getWorkerCommand()
	if n <= 1 || exe == "" {
		return p, nil
	}

	spawned := make([]*procWorker, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			w, err := spawnProcWorker(exe, args, hybridDeviceIndex(idx, n))
			if err == nil {
				spawned[idx] = w
			}
		}(i)
	}
	wg.Wait()

	var alive []*procWorker
	for _, w := range spawned {
		if w != nil {
			alive = append(alive, w)
		}
	}
	if len(alive) == 0 {
		return p, nil
	}
	p.workers = alive
	p.free = make(chan *procWorker, len(alive))
	for _, w := range alive {
		p.free <- w
	}
	return p, nil
}

func (p *Pool) Workers() int {
	p.mu.Lock()
	n := len(p.workers)
	p.mu.Unlock()
	if n > 0 {
		return n
	}
	return 1
}

func (p *Pool) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	close(p.done)
	workers := p.workers
	p.workers = nil
	p.mu.Unlock()

	var wg sync.WaitGroup
	for _, w := range workers {
		wg.Add(1)
		go func(w *procWorker) {
			defer wg.Done()
			w.close()
		}(w)
	}
	wg.Wait()
	return nil
}

func (p *Pool) Recognize(ctx context.Context, img *image.RGBA, opt Options) ([]Line, error) {
	if err := checkContext(ctx); err != nil {
		return nil, err
	}
	if img == nil || img.Rect.Empty() {
		return nil, errors.New("ocr: empty image")
	}
	if opt.Level == 0 && p.level != 0 {
		opt.Level = p.level
	}
	if p.free == nil {
		return RecognizeWithOptions(ctx, img, opt)
	}
	for attempt := 0; attempt < 2; attempt++ {
		w, err := p.acquire(ctx)
		if err != nil {
			return nil, err
		}
		lines, err := w.recognizeRGBA(ctx, img, opt)
		if err != nil && w.dead.Load() {
			p.removeWorker(w)
			w.close()
			if ctx != nil && ctx.Err() != nil {
				return nil, ctx.Err()
			}
			// Respawn a replacement worker instead of executing a crashing image
			// inside the main GUI process (P1-2 / P1-3).
			p.maybeReplace(w.devIdx)
			if attempt == 0 {
				continue
			}
			return nil, err
		}
		p.release(w)
		return lines, err
	}
	return nil, errPoolExhausted
}

func (p *Pool) RecognizeEncoded(ctx context.Context, data []byte, imgW, imgH int, opt Options) ([]Line, error) {
	if err := checkContext(ctx); err != nil {
		return nil, err
	}
	if len(data) == 0 || imgW <= 0 || imgH <= 0 {
		return nil, errors.New("ocr: empty image")
	}
	if opt.Level == 0 && p.level != 0 {
		opt.Level = p.level
	}
	if p.free == nil {
		return RecognizeEncoded(ctx, data, imgW, imgH, opt)
	}
	for attempt := 0; attempt < 2; attempt++ {
		w, err := p.acquire(ctx)
		if err != nil {
			return nil, err
		}
		lines, err := w.recognizeEncoded(ctx, data, imgW, imgH, opt)
		if err != nil && w.dead.Load() {
			p.removeWorker(w)
			w.close()
			if ctx != nil && ctx.Err() != nil {
				return nil, ctx.Err()
			}
			p.maybeReplace(w.devIdx)
			if attempt == 0 {
				continue
			}
			return nil, err
		}
		p.release(w)
		return lines, err
	}
	return nil, errPoolExhausted
}

func (p *Pool) acquire(ctx context.Context) (*procWorker, error) {
	if ctx == nil {
		select {
		case w := <-p.free:
			return w, nil
		case <-p.allDead:
			return nil, errPoolExhausted
		case <-p.done:
			return nil, errors.New("ocr: pool closed")
		}
	}
	select {
	case w := <-p.free:
		return w, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-p.allDead:
		return nil, errPoolExhausted
	case <-p.done:
		return nil, errors.New("ocr: pool closed")
	}
}

func (p *Pool) release(w *procWorker) {
	p.mu.Lock()
	closed := p.closed
	p.mu.Unlock()
	if closed || w.dead.Load() {
		p.removeWorker(w)
		w.close()
		return
	}
	// Recycle Vision worker periodically on long multi-hundred-page books so
	// native CoreML/Espresso caches stay bounded (ADR-0006 §1). Spawn the
	// replacement BEFORE closing the old worker so a spawn failure preserves
	// pool capacity instead of shrinking it.
	if w.jobs >= maxJobsPerWorker {
		exe, args := getWorkerCommand()
		if exe != "" {
			if nw, err := spawnProcWorker(exe, args, w.devIdx); err == nil {
				p.mu.Lock()
				if p.closed {
					p.mu.Unlock()
					nw.close()
					w.close()
					return
				}
				for i, cur := range p.workers {
					if cur == w {
						p.workers[i] = nw
						break
					}
				}
				p.mu.Unlock()
				w.close()
				p.free <- nw
				return
			}
		}
		// Replacement spawn failed: keep the healthy existing worker alive.
		w.jobs = 0
	}
	p.free <- w
}

func (p *Pool) removeWorker(target *procWorker) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i, w := range p.workers {
		if w == target {
			p.workers = append(p.workers[:i], p.workers[i+1:]...)
			break
		}
	}
}

func (p *Pool) markAllDeadIfEmpty() {
	p.mu.Lock()
	if len(p.workers) == 0 && !p.allDeadSet {
		p.allDeadSet = true
		close(p.allDead)
	}
	p.mu.Unlock()
}

func (p *Pool) maybeReplace(devIdx int) {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.mu.Unlock()

	exe, args := getWorkerCommand()
	if exe == "" {
		p.markAllDeadIfEmpty()
		return
	}
	nw, err := spawnProcWorker(exe, args, devIdx)
	if err != nil {
		p.markAllDeadIfEmpty()
		return
	}
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		nw.close()
		return
	}
	p.workers = append(p.workers, nw)
	p.mu.Unlock()
	p.free <- nw
}

func spawnProcWorker(exe string, args []string, devIdx int) (*procWorker, error) {
	shmFile, err := os.CreateTemp("", "gotero-ocr-*.shm")
	if err != nil {
		return nil, err
	}
	// Unlink immediately so the backing inode disappears even on SIGKILL.
	_ = os.Remove(shmFile.Name())
	if err := shmFile.Truncate(initialShmSize); err != nil {
		_ = shmFile.Close()
		return nil, err
	}
	shm, err := unix.Mmap(int(shmFile.Fd()), 0, initialShmSize, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED)
	if err != nil {
		_ = shmFile.Close()
		return nil, err
	}

	cmd := exec.Command(exe, args...)
	cmd.Env = append(os.Environ(), fmt.Sprintf("%s=%d", workerDeviceEnv, devIdx))
	cmd.ExtraFiles = []*os.File{shmFile} // fd 3 in child
	cmd.Stderr = io.Discard

	inPipe, err := cmd.StdinPipe()
	if err != nil {
		_ = unix.Munmap(shm)
		_ = shmFile.Close()
		return nil, err
	}
	outPipe, err := cmd.StdoutPipe()
	if err != nil {
		_ = inPipe.Close()
		_ = unix.Munmap(shm)
		_ = shmFile.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		_ = inPipe.Close()
		_ = outPipe.Close()
		_ = unix.Munmap(shm)
		_ = shmFile.Close()
		return nil, err
	}
	return &procWorker{
		cmd:     cmd,
		in:      inPipe,
		out:     bufio.NewReaderSize(outPipe, 64<<10),
		outRaw:  outPipe,
		shmFile: shmFile,
		shm:     shm,
		shmSize: initialShmSize,
		devIdx:  devIdx,
	}, nil
}

func (w *procWorker) ensureShm(need int) error {
	if int64(need) <= w.shmSize {
		return nil
	}
	newSize := w.shmSize
	for newSize < int64(need) {
		newSize *= 2
	}
	if err := unix.Munmap(w.shm); err != nil {
		return err
	}
	w.shm = nil
	if err := w.shmFile.Truncate(newSize); err != nil {
		return err
	}
	m, err := unix.Mmap(int(w.shmFile.Fd()), 0, int(newSize), unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED)
	if err != nil {
		return err
	}
	w.shm = m
	w.shmSize = newSize
	return nil
}

func (w *procWorker) kill() {
	w.dead.Store(true)
	if w.cmd != nil && w.cmd.Process != nil {
		_ = w.cmd.Process.Kill()
	}
}

func (w *procWorker) close() {
	w.closeM.Do(func() {
		w.dead.Store(true)
		if w.in != nil {
			_ = w.in.Close()
		}
		if w.outRaw != nil {
			_ = w.outRaw.Close()
		}
		if w.cmd != nil {
			if w.cmd.Process != nil {
				_ = w.cmd.Process.Kill()
			}
			_ = w.cmd.Wait()
		}
		if w.shm != nil {
			_ = unix.Munmap(w.shm)
			w.shm = nil
		}
		if w.shmFile != nil {
			_ = w.shmFile.Close()
			w.shmFile = nil
		}
	})
}

func (w *procWorker) recognizeRGBA(ctx context.Context, img *image.RGBA, opt Options) ([]Line, error) {
	width, height := img.Rect.Dx(), img.Rect.Dy()
	stride := width * 4
	dataLen := height * stride
	if err := w.ensureShm(dataLen); err != nil {
		w.kill()
		return nil, err
	}
	if img.Rect.Min.X == 0 && img.Rect.Min.Y == 0 && img.Stride == stride {
		copy(w.shm[:dataLen], img.Pix[:dataLen])
	} else {
		for y := 0; y < height; y++ {
			srcOff := img.PixOffset(img.Rect.Min.X, img.Rect.Min.Y+y)
			copy(w.shm[y*stride:(y+1)*stride], img.Pix[srcOff:srcOff+stride])
		}
	}
	lines, err := w.roundTrip(ctx, ipcReqHeader{
		Format:    ipcFmtRGBA,
		Level:     opt.Level,
		Width:     width,
		Height:    height,
		Stride:    stride,
		DataLen:   dataLen,
		ShmSize:   w.shmSize,
		Languages: opt.Languages,
	})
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

func (w *procWorker) recognizeEncoded(ctx context.Context, data []byte, imgW, imgH int, opt Options) ([]Line, error) {
	if err := w.ensureShm(len(data)); err != nil {
		w.kill()
		return nil, err
	}
	copy(w.shm[:len(data)], data)
	return w.roundTrip(ctx, ipcReqHeader{
		Format:    ipcFmtEncoded,
		Level:     opt.Level,
		Width:     imgW,
		Height:    imgH,
		Stride:    0,
		DataLen:   len(data),
		ShmSize:   w.shmSize,
		Languages: opt.Languages,
	})
}

func (w *procWorker) roundTrip(ctx context.Context, req ipcReqHeader) ([]Line, error) {
	var stop func() bool
	if ctx != nil {
		stop = context.AfterFunc(ctx, func() {
			w.kill()
		})
		defer stop()
	}
	if err := writeIPCReq(w.in, req); err != nil {
		w.kill()
		if ctx != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	lines, err := readIPCResp(w.out)
	w.jobs++
	if w.shm != nil && w.shmSize > maxRetainedShmSize {
		// Advise kernel to reclaim oversized shared-memory pages immediately (ADR-0006 §1).
		_ = unix.Madvise(w.shm, unix.MADV_FREE)
	}
	if err != nil {
		if ctx != nil && ctx.Err() != nil {
			w.kill()
			return nil, ctx.Err()
		}
		// Application errors returned cleanly via ipcStatusErr leave the worker
		// stream synchronized; any other read/protocol error kills the worker.
		var appErr *ipcAppError
		if !errors.As(err, &appErr) {
			w.kill()
		}
		return nil, err
	}
	return lines, nil
}

// RunWorkerMain runs the headless OCR worker loop for a subprocess launched
// with WorkerArg. It reads requests over stdin + shared memory (fd 3) and
// writes binary results to stdout until stdin closes.
func RunWorkerMain() {
	// Isolate the binary IPC stdout stream from any incidental stdout writes.
	outFD, err := unix.Dup(1)
	if err != nil {
		os.Exit(2)
	}
	_ = unix.Dup2(2, 1)
	ipcOut := os.NewFile(uintptr(outFD), "ocr-ipc-out")
	defer ipcOut.Close()

	if err := load(); err != nil {
		os.Exit(3)
	}

	devIdx := -1
	if s := os.Getenv(workerDeviceEnv); s != "" {
		if v, err := strconv.Atoi(s); err == nil {
			devIdx = v
		}
	}

	const shmFD = 3
	var shm []byte
	var shmSize int64
	defer func() {
		if shm != nil {
			_ = unix.Munmap(shm)
		}
		_ = unix.Close(shmFD)
	}()

	in := bufio.NewReaderSize(os.Stdin, 64<<10)
	bg := context.Background()

	for {
		req, err := readIPCReq(in)
		if err != nil {
			return
		}
		if req.ShmSize <= 0 || int64(req.DataLen) > req.ShmSize {
			_ = writeIPCResp(ipcOut, nil, errors.New("ocr: invalid shared memory request"))
			continue
		}
		if shm == nil || req.ShmSize != shmSize {
			if shm != nil {
				_ = unix.Munmap(shm)
				shm = nil
				shmSize = 0
			}
			m, err := unix.Mmap(shmFD, 0, int(req.ShmSize), unix.PROT_READ, unix.MAP_SHARED)
			if err != nil {
				_ = writeIPCResp(ipcOut, nil, fmt.Errorf("ocr: worker mmap failed: %w", err))
				return
			}
			shm = m
			shmSize = req.ShmSize
		}

		opt := Options{
			Languages: req.Languages,
			Level:     req.Level,
		}
		var lines []Line
		switch req.Format {
		case ipcFmtRGBA:
			lines, err = recognizeRGBA(bg, shm[:req.DataLen], req.Width, req.Height, req.Stride, image.Point{}, opt, devIdx)
		case ipcFmtEncoded:
			lines, err = recognizeEncoded(bg, shm[:req.DataLen], req.Width, req.Height, opt, devIdx)
		default:
			err = fmt.Errorf("ocr: unknown format %d", req.Format)
		}
		if werr := writeIPCResp(ipcOut, lines, err); werr != nil {
			return
		}
	}
}
