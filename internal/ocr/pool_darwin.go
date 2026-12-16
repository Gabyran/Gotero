//go:build darwin

package ocr

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"
)

const (
	workerDeviceEnv        = "GOTERO_OCR_DEVICE"
	initialShmSize         = 4 << 20
	maxRetainedShmSize     = 16 << 20
	maxAccurateProcs       = 4
	maxFastProcs           = 6
	maxJobsPerWorker       = 100
	accurateWorkerMem      = 260 << 20
	fastWorkerMem          = 100 << 20
	defaultWarmIdleTimeout = 4 * time.Minute
)

var (
	workerCmdMu   sync.RWMutex
	workerCmdExe  string
	workerCmdArgs []string

	warmMu          sync.Mutex
	warmGen         uint64
	warmIdleTimeout = defaultWarmIdleTimeout
	warmSlots       = map[Level]*warmSlot{}

	warmupImgOnce sync.Once
	warmupImg     *image.RGBA
)

func SetWorkerCommand(exe string, args ...string) {
	workerCmdMu.Lock()
	changed := workerCmdExe != exe || !slices.Equal(workerCmdArgs, args)
	workerCmdExe = exe
	if len(args) > 0 {
		workerCmdArgs = append([]string(nil), args...)
	} else {
		workerCmdArgs = nil
	}
	workerCmdMu.Unlock()
	if changed {
		ShutdownWarmPools()
	}
}

func getWorkerCommand() (string, []string) {
	workerCmdMu.RLock()
	exe := workerCmdExe
	args := workerCmdArgs
	workerCmdMu.RUnlock()
	return exe, args
}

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
		return workerIdx
	}
	if totalWorkers == 3 {
		return workerIdx
	}
	switch {
	case workerIdx < 2:
		return 0
	case workerIdx < 4:
		return 1
	default:
		return 2
	}
}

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
	cmd.ExtraFiles = []*os.File{shmFile}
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

		_ = unix.Madvise(w.shm, unix.MADV_FREE)
	}
	if err != nil {
		if ctx != nil && ctx.Err() != nil {
			w.kill()
			return nil, ctx.Err()
		}

		var appErr *ipcAppError
		if !errors.As(err, &appErr) {
			w.kill()
		}
		return nil, err
	}
	return lines, nil
}

func RunWorkerMain() {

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

type warmSlot struct {
	gen     uint64
	pool    *Pool
	readyCh chan struct{}
	warming bool
	inUse   bool
	cancel  context.CancelFunc
	warmWG  sync.WaitGroup
	timer   *time.Timer
}

type warmPoolLease struct {
	pool       *Pool
	slot       *warmSlot
	level      Level
	gen        uint64
	maxWorkers int
	closed     atomic.Bool
}

var errLeaseClosed = errors.New("ocr: pool closed")

func (l *warmPoolLease) Workers() int {
	if l.closed.Load() || l.pool == nil {
		return 0
	}
	n := l.pool.Workers()
	if l.maxWorkers > 0 && n > l.maxWorkers {
		return l.maxWorkers
	}
	return n
}

func (l *warmPoolLease) Recognize(ctx context.Context, img *image.RGBA, opt Options) ([]Line, error) {
	if l.closed.Load() || l.pool == nil {
		return nil, errLeaseClosed
	}
	return l.pool.Recognize(ctx, img, opt)
}

func (l *warmPoolLease) RecognizeEncoded(ctx context.Context, data []byte, imgW, imgH int, opt Options) ([]Line, error) {
	if l.closed.Load() || l.pool == nil {
		return nil, errLeaseClosed
	}
	return l.pool.RecognizeEncoded(ctx, data, imgW, imgH, opt)
}

func (l *warmPoolLease) Close() error {
	if l.closed.Swap(true) {
		return nil
	}
	p := l.pool
	if p == nil {
		return nil
	}

	warmMu.Lock()
	if l.slot != nil {
		slot := l.slot
		slot.inUse = false
		if l.gen != warmGen || warmSlots[l.level] != slot || !p.isHealthy() {
			if warmSlots[l.level] == slot {
				delete(warmSlots, l.level)
			}
			if slot.timer != nil {
				slot.timer.Stop()
				slot.timer = nil
			}
			warmMu.Unlock()
			closeWarmSlot(slot)
			return nil
		}
		if !slot.warming {
			armWarmSlotTimerLocked(l.level, slot)
		}
		warmMu.Unlock()
		return nil
	}

	if l.gen == warmGen && warmSlots[l.level] == nil && p.isHealthy() && p.Workers() == DefaultPoolWorkers(l.level) {
		slot := &warmSlot{
			gen:  l.gen,
			pool: p,
		}
		warmSlots[l.level] = slot
		armWarmSlotTimerLocked(l.level, slot)
		warmMu.Unlock()
		return nil
	}
	warmMu.Unlock()
	return p.Close()
}

func (p *Pool) isHealthy() bool {
	if p == nil || p.free == nil {
		return false
	}
	p.mu.Lock()
	ok := !p.closed && !p.allDeadSet && len(p.workers) > 0
	p.mu.Unlock()
	return ok
}

func setWarmPoolIdleTimeout(d time.Duration) time.Duration {
	warmMu.Lock()
	prev := warmIdleTimeout
	warmIdleTimeout = d
	warmMu.Unlock()
	return prev
}

func warmupImage() *image.RGBA {
	warmupImgOnce.Do(func() {
		img := image.NewRGBA(image.Rect(0, 0, 96, 40))
		white := color.RGBA{255, 255, 255, 255}
		for y := 0; y < 40; y++ {
			for x := 0; x < 96; x++ {
				img.SetRGBA(x, y, white)
			}
		}
		black := color.RGBA{0, 0, 0, 255}
		fill := func(x0, y0, x1, y1 int) {
			for y := y0; y < y1; y++ {
				for x := x0; x < x1; x++ {
					img.SetRGBA(x, y, black)
				}
			}
		}
		fill(8, 8, 12, 32)
		fill(20, 8, 24, 32)
		fill(8, 18, 24, 22)
		fill(34, 10, 62, 14)
		fill(34, 18, 62, 22)
		fill(34, 26, 62, 30)
		fill(46, 6, 50, 34)
		warmupImg = img
	})
	return warmupImg
}

func warmPoolWorkers(ctx context.Context, p *Pool, level Level) {
	n := p.Workers()
	img := warmupImage()
	opt := Options{Level: level}
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ctx.Err() != nil {
				return
			}
			var w *procWorker
			select {
			case w = <-p.free:
			default:
				return
			}
			_, err := w.recognizeRGBA(ctx, img, opt)
			if err != nil && w.dead.Load() {
				p.removeWorker(w)
				w.close()
				if ctx.Err() == nil {
					p.maybeReplace(w.devIdx)
				}
				return
			}
			if w.jobs > 0 {
				w.jobs--
			}
			p.release(w)
		}()
	}
	wg.Wait()
}

func closeWarmSlot(slot *warmSlot) {
	if slot == nil {
		return
	}
	if slot.timer != nil {
		slot.timer.Stop()
	}
	if slot.cancel != nil {
		slot.cancel()
	}
	slot.warmWG.Wait()
	if slot.pool != nil {
		_ = slot.pool.Close()
	}
}

func armWarmSlotTimerLocked(level Level, slot *warmSlot) {
	if slot.timer != nil {
		slot.timer.Stop()
		slot.timer = nil
	}
	d := warmIdleTimeout
	if d <= 0 {
		return
	}
	gen := slot.gen
	slot.timer = time.AfterFunc(d, func() {
		warmMu.Lock()
		if warmSlots[level] != slot || slot.gen != gen || slot.inUse || slot.warming {
			warmMu.Unlock()
			return
		}
		delete(warmSlots, level)
		slot.timer = nil
		warmMu.Unlock()
		closeWarmSlot(slot)
	})
}

func Prewarm(level Level) {
	if !Available() {
		return
	}
	exe, _ := getWorkerCommand()
	if exe == "" {
		return
	}
	n := DefaultPoolWorkers(level)
	if n <= 1 {
		return
	}

	warmMu.Lock()
	if slot := warmSlots[level]; slot != nil {
		if slot.inUse || slot.warming {
			warmMu.Unlock()
			return
		}
		if slot.pool != nil && slot.pool.isHealthy() {
			armWarmSlotTimerLocked(level, slot)
			warmMu.Unlock()
			return
		}
		delete(warmSlots, level)
		if slot.timer != nil {
			slot.timer.Stop()
			slot.timer = nil
		}
		dead := slot
		warmMu.Unlock()
		closeWarmSlot(dead)
		warmMu.Lock()
		if warmSlots[level] != nil {
			warmMu.Unlock()
			return
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	slot := &warmSlot{
		gen:     warmGen,
		readyCh: make(chan struct{}),
		warming: true,
		cancel:  cancel,
	}
	gen := slot.gen
	warmSlots[level] = slot
	slot.warmWG.Add(1)
	warmMu.Unlock()

	go func() {
		defer slot.warmWG.Done()
		p, err := NewPool(PoolOptions{Workers: n, Level: level})
		warmMu.Lock()
		if err != nil || p == nil || p.free == nil || gen != warmGen || warmSlots[level] != slot {
			slot.warming = false
			close(slot.readyCh)
			if warmSlots[level] == slot {
				delete(warmSlots, level)
			}
			warmMu.Unlock()
			if p != nil {
				_ = p.Close()
			}
			return
		}
		slot.pool = p
		close(slot.readyCh)
		warmMu.Unlock()

		warmPoolWorkers(ctx, p, level)

		warmMu.Lock()
		slot.warming = false
		if gen != warmGen || warmSlots[level] != slot {
			inUse := slot.inUse
			warmMu.Unlock()
			if !inUse {
				_ = p.Close()
			}
			return
		}
		if !slot.inUse {
			if !p.isHealthy() {
				delete(warmSlots, level)
				warmMu.Unlock()
				_ = p.Close()
				return
			}
			armWarmSlotTimerLocked(level, slot)
		}
		warmMu.Unlock()
	}()
}

func ShutdownWarmPools() {
	warmMu.Lock()
	warmGen++
	var toClose []*warmSlot
	for level, slot := range warmSlots {
		delete(warmSlots, level)
		if slot.timer != nil {
			slot.timer.Stop()
			slot.timer = nil
		}
		if !slot.inUse {
			toClose = append(toClose, slot)
		}
	}
	warmMu.Unlock()

	var wg sync.WaitGroup
	for _, slot := range toClose {
		wg.Add(1)
		go func(s *warmSlot) {
			defer wg.Done()
			closeWarmSlot(s)
		}(slot)
	}
	wg.Wait()
}

func spawnLeasedPool(level Level, want, defaultN int, gen uint64) (Backend, error) {
	spawnN := want
	if spawnN <= 0 {
		spawnN = defaultN
	}
	p, err := NewPool(PoolOptions{Workers: spawnN, Level: level})
	if err != nil {
		return nil, err
	}
	if p.free == nil {
		return p, nil
	}
	return &warmPoolLease{
		pool:       p,
		level:      level,
		gen:        gen,
		maxWorkers: want,
	}, nil
}

func acquireSystemBackend(opt PoolOptions) (Backend, error) {
	if err := load(); err != nil {
		return nil, err
	}
	exe, _ := getWorkerCommand()
	if exe == "" {
		return NewPool(opt)
	}
	want := opt.Workers
	defaultN := DefaultPoolWorkers(opt.Level)

	for attempt := 0; attempt < 2; attempt++ {
		warmMu.Lock()
		slot := warmSlots[opt.Level]
		if slot != nil && !slot.inUse {
			if slot.pool != nil {
				if slot.timer != nil {
					slot.timer.Stop()
					slot.timer = nil
				}
				if !slot.pool.isHealthy() {
					delete(warmSlots, opt.Level)
					dead := slot
					warmMu.Unlock()
					closeWarmSlot(dead)
					continue
				}
				if want <= 0 || slot.pool.Workers() >= want {
					slot.inUse = true
					lease := &warmPoolLease{
						pool:       slot.pool,
						slot:       slot,
						level:      opt.Level,
						gen:        slot.gen,
						maxWorkers: want,
					}
					warmMu.Unlock()
					return lease, nil
				}
			} else if slot.warming {
				ready := slot.readyCh
				warmMu.Unlock()
				<-ready
				continue
			}
		}
		gen := warmGen
		warmMu.Unlock()
		return spawnLeasedPool(opt.Level, want, defaultN, gen)
	}

	warmMu.Lock()
	gen := warmGen
	warmMu.Unlock()
	return spawnLeasedPool(opt.Level, want, defaultN, gen)
}
