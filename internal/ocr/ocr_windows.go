//go:build windows

package ocr

import (
	"context"
	"errors"
	"fmt"
	"image"
	"runtime"
	"sync"
	"time"
	"unsafe"
)

const (
	bgra8PixelFormat        = 87
	bitmapBufferAccessWrite = 2

	asyncStatusCompleted = 1
	asyncStatusCanceled  = 2
	asyncStatusError     = 3

	maxLanguageAttempts = 3
	pollInterval        = 2 * time.Millisecond
	recognizeTimeout    = 5 * time.Minute
)

const (
	slotQueryInterface = 0
	slotRelease        = 2

	slotMemoryBufferByteAccessGetBuffer = 3
	slotMemoryBufferCreateReference     = 6

	slotClosableClose = 6

	slotLanguageTag = 6

	slotLanguageFactoryCreate = 6

	slotOcrEngineStaticsMaxImageDimension   = 6
	slotOcrEngineStaticsAvailableLanguages  = 7
	slotOcrEngineStaticsFromLanguage        = 9
	slotOcrEngineStaticsFromUserProfileLang = 10

	slotOcrEngineRecognizeAsync     = 6
	slotOcrEngineRecognizerLanguage = 7

	slotOcrResultLines = 6
	slotOcrLineWords   = 6
	slotOcrLineText    = 7
	slotOcrWordRect    = 6
	slotOcrWordText    = 7

	slotVectorGetAt = 6
	slotVectorSize  = 7

	slotSoftwareBitmapFactoryCreate = 6
	slotSoftwareBitmapLockBuffer    = 15
	slotBitmapBufferPlane           = 7

	slotAsyncOperationResults = 8

	slotAsyncInfoStatus    = 7
	slotAsyncInfoErrorCode = 8
	slotAsyncInfoCancel    = 9
)

type winRect struct {
	X, Y, Width, Height float32
}

type bitmapPlaneDescription struct {
	StartIndex int32
	Width      int32
	Height     int32
	Stride     int32
}

var (
	engineOnce    sync.Once
	engineErr     error
	engineStatics unsafe.Pointer
	engineMaxDim  uint32
	engineLangs   []string
)

func Available() bool { return loadEngine() == nil && len(engineLangs) > 0 }

func loadEngine() error {
	engineOnce.Do(func() { engineErr = loadEngineOnce() })
	return engineErr
}

func loadEngineOnce() error {
	return runOnMTA(func() error {
		statics, err := activationFactory("Windows.Media.Ocr.OcrEngine", iidOcrEngineStatics)
		if err != nil {
			return fmt.Errorf("%w: %v", ErrUnavailable, err)
		}
		maxDim := new(uint32)
		if hr := winrtCall(statics, slotOcrEngineStaticsMaxImageDimension, uintptr(unsafe.Pointer(maxDim))); failedHR(hr) {
			winrtRelease(statics)
			return fmt.Errorf("%w: %v", ErrUnavailable, hrError("OcrEngine.MaxImageDimension", hr))
		}
		langs, err := availableLanguages(statics)
		if err != nil {
			winrtRelease(statics)
			return fmt.Errorf("%w: %v", ErrUnavailable, err)
		}
		engineStatics, engineMaxDim, engineLangs = statics, *maxDim, langs
		return nil
	})
}

type mtaJob struct {
	fn   func() error
	done chan error
}

var (
	mtaOnce sync.Once
	mtaJobs chan mtaJob
	mtaErr  error
)

func apartment() error {
	mtaOnce.Do(func() {
		mtaJobs = make(chan mtaJob)
		ready := make(chan error, 1)
		go func() {
			runtime.LockOSThread()
			if err := roInitialize(); err != nil {
				ready <- err
				return
			}
			ready <- nil
			for job := range mtaJobs {
				job.done <- runJob(job.fn)
			}
		}()
		mtaErr = <-ready
	})
	return mtaErr
}

func runJob(fn func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("ocr: %v", r)
		}
	}()
	return fn()
}

func runOnMTA(fn func() error) error {
	if err := apartment(); err != nil {
		return err
	}
	done := make(chan error, 1)
	mtaJobs <- mtaJob{fn: fn, done: done}
	return <-done
}

func availableLanguages(statics unsafe.Pointer) ([]string, error) {
	var vec unsafe.Pointer
	if hr := winrtCall(statics, slotOcrEngineStaticsAvailableLanguages, uintptr(unsafe.Pointer(&vec))); failedHR(hr) {
		return nil, hrError("OcrEngine.AvailableRecognizerLanguages", hr)
	}
	if vec == nil {
		return nil, nil
	}
	defer winrtRelease(vec)
	size := new(uint32)
	if hr := winrtCall(vec, slotVectorSize, uintptr(unsafe.Pointer(size))); failedHR(hr) {
		return nil, hrError("IVectorView.Size", hr)
	}
	out := make([]string, 0, *size)
	for i := uint32(0); i < *size; i++ {
		var lang unsafe.Pointer
		if hr := winrtCall(vec, slotVectorGetAt, uintptr(i), uintptr(unsafe.Pointer(&lang))); failedHR(hr) || lang == nil {
			continue
		}
		if tag := languageTag(lang); tag != "" {
			out = append(out, tag)
		}
		winrtRelease(lang)
	}
	return out, nil
}

func languageTag(lang unsafe.Pointer) string {
	return propertyString(lang, slotLanguageTag)
}

func propertyString(obj unsafe.Pointer, index int) string {
	var h uintptr
	if hr := winrtCall(obj, index, uintptr(unsafe.Pointer(&h))); failedHR(hr) || h == 0 {
		return ""
	}
	defer deleteHString(h)
	return hstringText(h)
}

func Recognize(ctx context.Context, img *image.RGBA, languages []string) ([]Line, error) {
	if err := checkContext(ctx); err != nil {
		return nil, err
	}
	if err := loadEngine(); err != nil {
		return nil, err
	}
	if img == nil || img.Rect.Empty() {
		return nil, errors.New("ocr: empty image")
	}
	var lines []Line
	err := runOnMTA(func() error {
		var err error
		lines, err = recognizeOnThread(ctx, img, languages)
		return err
	})
	if err != nil {
		return nil, err
	}
	return lines, nil
}

func recognizeOnThread(ctx context.Context, img *image.RGBA, languages []string) ([]Line, error) {
	engines, err := createEngines(languages)
	if err != nil {
		return nil, err
	}
	defer func() {
		for _, eng := range engines {
			winrtRelease(eng)
		}
	}()

	src := img.Rect
	dw, dh := fitBitmapSize(src.Dx(), src.Dy(), int(engineMaxDim), minBitmapSide)
	pix := bgraPixels(img, dw, dh)
	if len(pix) == 0 {
		return nil, errors.New("ocr: empty image")
	}
	bmp, err := newSoftwareBitmap(pix, dw, dh)
	if err != nil {
		return nil, err
	}
	defer winrtRelease(bmp)
	scale := newBitmapScale(src, dw, dh)

	var best []Line
	bestScore := -1
	var lastErr error
	for _, eng := range engines {
		if err := checkContext(ctx); err != nil {
			return nil, err
		}
		lines, err := recognizeWith(ctx, eng, bmp, scale)
		if err != nil {
			if ctx != nil && ctx.Err() != nil {
				return nil, ctx.Err()
			}
			lastErr = err
			continue
		}
		if score := textScore(lines); bestScore < 0 || score > bestScore {
			best, bestScore = lines, score
		}
	}
	if best == nil {
		if lastErr != nil {
			return nil, lastErr
		}
		return nil, nil
	}
	return best, nil
}

func createEngines(want []string) ([]unsafe.Pointer, error) {
	if len(engineLangs) == 0 {
		return nil, &LanguageError{Requested: want}
	}
	if len(want) == 0 {
		var engines []unsafe.Pointer
		primary := ""
		if eng := userProfileEngine(); eng != nil {
			engines = append(engines, eng)
			primary = engineLanguage(eng)
		}
		for _, tag := range engineLangs {
			if len(engines) >= maxLanguageAttempts {
				break
			}
			if primary != "" && langMatches(primary, tag) {
				continue
			}
			if eng := engineFor(tag); eng != nil {
				engines = append(engines, eng)
			}
		}
		if len(engines) == 0 {
			return nil, &LanguageError{Available: engineLangs}
		}
		return engines, nil
	}
	var engines []unsafe.Pointer
	var used []string
	for _, w := range want {
		matched := ""
		for _, tag := range engineLangs {
			if langMatches(w, tag) {
				matched = tag
				break
			}
		}
		if matched == "" || containsTag(used, matched) {
			continue
		}
		eng := engineFor(matched)
		if eng == nil {
			continue
		}
		used = append(used, matched)
		engines = append(engines, eng)
	}
	if len(engines) == 0 {
		return nil, &LanguageError{Requested: want, Available: engineLangs}
	}
	return engines, nil
}

func containsTag(tags []string, tag string) bool {
	for _, t := range tags {
		if t == tag {
			return true
		}
	}
	return false
}

func userProfileEngine() unsafe.Pointer {
	var eng unsafe.Pointer
	if hr := winrtCall(engineStatics, slotOcrEngineStaticsFromUserProfileLang, uintptr(unsafe.Pointer(&eng))); failedHR(hr) {
		return nil
	}
	return eng
}

func engineFor(tag string) unsafe.Pointer {
	lang, err := newLanguage(tag)
	if err != nil || lang == nil {
		return nil
	}
	defer winrtRelease(lang)
	var eng unsafe.Pointer
	if hr := winrtCall(engineStatics, slotOcrEngineStaticsFromLanguage, uintptr(lang), uintptr(unsafe.Pointer(&eng))); failedHR(hr) {
		return nil
	}
	return eng
}

func engineLanguage(eng unsafe.Pointer) string {
	var lang unsafe.Pointer
	if hr := winrtCall(eng, slotOcrEngineRecognizerLanguage, uintptr(unsafe.Pointer(&lang))); failedHR(hr) || lang == nil {
		return ""
	}
	defer winrtRelease(lang)
	return languageTag(lang)
}

func newLanguage(tag string) (unsafe.Pointer, error) {
	factory, err := activationFactory("Windows.Globalization.Language", iidLanguageFactory)
	if err != nil {
		return nil, err
	}
	defer winrtRelease(factory)
	h, err := newHString(tag)
	if err != nil {
		return nil, err
	}
	defer deleteHString(h)
	var lang unsafe.Pointer
	if hr := winrtCall(factory, slotLanguageFactoryCreate, h, uintptr(unsafe.Pointer(&lang))); failedHR(hr) {
		return nil, hrError("Language.Create", hr)
	}
	return lang, nil
}

func newSoftwareBitmap(pix []byte, w, h int) (unsafe.Pointer, error) {
	factory, err := activationFactory("Windows.Graphics.Imaging.SoftwareBitmap", iidSoftwareBitmapFactory)
	if err != nil {
		return nil, err
	}
	defer winrtRelease(factory)
	var bmp unsafe.Pointer
	hr := winrtCall(factory, slotSoftwareBitmapFactoryCreate,
		uintptr(bgra8PixelFormat), uintptr(w), uintptr(h), uintptr(unsafe.Pointer(&bmp)))
	if failedHR(hr) || bmp == nil {
		return nil, hrError("SoftwareBitmap.Create", hr)
	}
	var buf unsafe.Pointer
	hr = winrtCall(bmp, slotSoftwareBitmapLockBuffer, uintptr(bitmapBufferAccessWrite), uintptr(unsafe.Pointer(&buf)))
	if failedHR(hr) || buf == nil {
		winrtRelease(bmp)
		return nil, hrError("SoftwareBitmap.LockBuffer", hr)
	}
	err = writePixels(buf, pix, w, h)
	closeBuffer(buf)
	winrtRelease(buf)
	if err != nil {
		winrtRelease(bmp)
		return nil, err
	}
	return bmp, nil
}

func writePixels(buf unsafe.Pointer, pix []byte, w, h int) error {
	desc := new(bitmapPlaneDescription)
	if hr := winrtCall(buf, slotBitmapBufferPlane, 0, uintptr(unsafe.Pointer(desc))); failedHR(hr) {
		return hrError("BitmapBuffer.GetPlaneDescription", hr)
	}
	access := byteAccess(buf)
	if access == nil {
		return errors.New("ocr: cannot access bitmap buffer")
	}
	defer winrtRelease(access)
	data := new(unsafe.Pointer)
	capacity := new(uint32)
	if hr := winrtCall(access, slotMemoryBufferByteAccessGetBuffer, uintptr(unsafe.Pointer(data)), uintptr(unsafe.Pointer(capacity))); failedHR(hr) || *data == nil {
		return errors.New("ocr: bitmap buffer is empty")
	}
	stride := int(desc.Stride)
	if stride < w*4 {
		stride = w * 4
	}
	start := int(desc.StartIndex)
	if start < 0 || start+stride*(h-1)+w*4 > int(*capacity) {
		return errors.New("ocr: bitmap buffer is too small")
	}
	dst := unsafe.Slice((*byte)(*data), int(*capacity))
	for y := 0; y < h; y++ {
		off := start + y*stride
		copy(dst[off:off+w*4], pix[y*w*4:(y+1)*w*4])
	}
	return nil
}

func queryInterface(obj unsafe.Pointer, iid guid) unsafe.Pointer {
	id := new(guid)
	*id = iid
	var out unsafe.Pointer
	if hr := winrtCall(obj, slotQueryInterface, uintptr(unsafe.Pointer(id)), uintptr(unsafe.Pointer(&out))); failedHR(hr) {
		return nil
	}
	return out
}

func byteAccess(buf unsafe.Pointer) unsafe.Pointer {
	if access := queryInterface(buf, iidMemoryBufferByteAccess); access != nil {
		return access
	}
	mem := queryInterface(buf, iidMemoryBuffer)
	if mem == nil {
		return nil
	}
	defer winrtRelease(mem)
	var ref unsafe.Pointer
	if hr := winrtCall(mem, slotMemoryBufferCreateReference, uintptr(unsafe.Pointer(&ref))); failedHR(hr) || ref == nil {
		return nil
	}
	defer winrtRelease(ref)
	return queryInterface(ref, iidMemoryBufferByteAccess)
}

func closeBuffer(buf unsafe.Pointer) {
	var c unsafe.Pointer
	iid := new(guid)
	*iid = iidClosable
	if hr := winrtCall(buf, slotQueryInterface, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&c))); failedHR(hr) || c == nil {
		return
	}
	winrtCall(c, slotClosableClose)
	winrtRelease(c)
}

func recognizeWith(ctx context.Context, engine, bmp unsafe.Pointer, scale bitmapScale) ([]Line, error) {
	var op unsafe.Pointer
	if hr := winrtCall(engine, slotOcrEngineRecognizeAsync, uintptr(bmp), uintptr(unsafe.Pointer(&op))); failedHR(hr) || op == nil {
		return nil, hrError("OcrEngine.RecognizeAsync", hr)
	}
	defer winrtRelease(op)
	info := queryInterface(op, iidAsyncInfo)
	if info == nil {
		return nil, errors.New("ocr: async operation is not an IAsyncInfo")
	}
	defer winrtRelease(info)
	if err := waitAsync(ctx, info); err != nil {
		return nil, err
	}
	var result unsafe.Pointer
	if hr := winrtCall(op, slotAsyncOperationResults, uintptr(unsafe.Pointer(&result))); failedHR(hr) || result == nil {
		return nil, hrError("IAsyncOperation.GetResults", hr)
	}
	defer winrtRelease(result)
	return readResult(result, scale)
}

func waitAsync(ctx context.Context, info unsafe.Pointer) error {
	deadline := time.Now().Add(recognizeTimeout)
	status := new(int32)
	for {
		if hr := winrtCall(info, slotAsyncInfoStatus, uintptr(unsafe.Pointer(status))); failedHR(hr) {
			return hrError("IAsyncInfo.Status", hr)
		}
		switch *status {
		case asyncStatusCompleted:
			return nil
		case asyncStatusCanceled:
			return errors.New("ocr: recognition was canceled")
		case asyncStatusError:
			code := new(uintptr)
			winrtCall(info, slotAsyncInfoErrorCode, uintptr(unsafe.Pointer(code)))
			return fmt.Errorf("ocr: recognition failed (0x%08x)", uint32(*code))
		}
		if err := checkContext(ctx); err != nil {
			winrtCall(info, slotAsyncInfoCancel)
			return err
		}
		if time.Now().After(deadline) {
			winrtCall(info, slotAsyncInfoCancel)
			return errors.New("ocr: recognition timed out")
		}
		time.Sleep(pollInterval)
	}
}

func readResult(result unsafe.Pointer, scale bitmapScale) ([]Line, error) {
	var vec unsafe.Pointer
	if hr := winrtCall(result, slotOcrResultLines, uintptr(unsafe.Pointer(&vec))); failedHR(hr) || vec == nil {
		return nil, hrError("OcrResult.Lines", hr)
	}
	defer winrtRelease(vec)
	size := new(uint32)
	if hr := winrtCall(vec, slotVectorSize, uintptr(unsafe.Pointer(size))); failedHR(hr) {
		return nil, hrError("IVectorView.Size", hr)
	}
	raw := make([]rawLine, 0, *size)
	for i := uint32(0); i < *size; i++ {
		var line unsafe.Pointer
		if hr := winrtCall(vec, slotVectorGetAt, uintptr(i), uintptr(unsafe.Pointer(&line))); failedHR(hr) || line == nil {
			continue
		}
		rl := rawLine{Text: propertyString(line, slotOcrLineText)}
		rl.Words = readWords(line, scale)
		winrtRelease(line)
		raw = append(raw, rl)
	}
	return buildLines(raw), nil
}

func readWords(line unsafe.Pointer, scale bitmapScale) []rawWord {
	var vec unsafe.Pointer
	if hr := winrtCall(line, slotOcrLineWords, uintptr(unsafe.Pointer(&vec))); failedHR(hr) || vec == nil {
		return nil
	}
	defer winrtRelease(vec)
	size := new(uint32)
	if hr := winrtCall(vec, slotVectorSize, uintptr(unsafe.Pointer(size))); failedHR(hr) {
		return nil
	}
	out := make([]rawWord, 0, *size)
	for i := uint32(0); i < *size; i++ {
		var word unsafe.Pointer
		if hr := winrtCall(vec, slotVectorGetAt, uintptr(i), uintptr(unsafe.Pointer(&word))); failedHR(hr) || word == nil {
			continue
		}
		r := new(winRect)
		hr := winrtCall(word, slotOcrWordRect, uintptr(unsafe.Pointer(r)))
		text := propertyString(word, slotOcrWordText)
		winrtRelease(word)
		if failedHR(hr) {
			continue
		}
		bounds := scale.toImage(floatRect{
			X: float64(r.X),
			Y: float64(r.Y),
			W: float64(r.Width),
			H: float64(r.Height),
		})
		out = append(out, rawWord{Text: text, Bounds: bounds})
	}
	return out
}
