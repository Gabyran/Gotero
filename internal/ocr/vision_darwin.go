//go:build darwin

package ocr

import (
	"context"
	"errors"
	"fmt"
	"image"
	"math"
	"runtime"
	"sort"
	"sync"
	"unicode"
	"unicode/utf16"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

type cgRect struct {
	X, Y, Width, Height float64
}

type nsRange struct {
	Location uintptr
	Length   uintptr
}

const (
	kCGImageAlphaPremultipliedLast        = 1
	kCGBitmapByteOrder32Big               = 4 << 12
	nsUTF8StringEncoding                  = 4
	vnRequestTextRecognitionLevelAccurate = 0
	vnRequestTextRecognitionLevelFast     = 1
)

var (
	loadOnce sync.Once
	loadErr  error

	msgSendAddr uintptr
	poolPush    uintptr
	poolPop     uintptr

	cgColorSpaceCreateDeviceRGB  func() uintptr
	cgColorSpaceRelease          func(uintptr)
	cgDataProviderCreateWithData func(info, data unsafe.Pointer, size uintptr, releaseCallback uintptr) uintptr
	cgDataProviderRelease        func(uintptr)
	cgImageCreate                func(w, h, bpc, bpp, bpr, space uintptr, bitmapInfo uint32, provider uintptr, decode unsafe.Pointer, shouldInterpolate bool, intent uintptr) uintptr
	cgImageRelease               func(uintptr)

	msgFloat func(objc.ID, objc.SEL) float32

	selMu    sync.RWMutex
	selCache = map[string]objc.SEL{}
	clsCache = map[string]objc.ID{}

	computeDevOnce  sync.Once
	computeStageKey objc.ID
	computeDevices  []objc.ID
)

func load() error {
	loadOnce.Do(func() { loadErr = doLoad() })
	return loadErr
}

func doLoad() error {
	objcLib, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_GLOBAL|purego.RTLD_NOW)
	if err != nil {
		return fmt.Errorf("ocr: %w", err)
	}
	cgLib, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_GLOBAL|purego.RTLD_NOW)
	if err != nil {
		return fmt.Errorf("ocr: %w", err)
	}
	if _, err := purego.Dlopen("/System/Library/Frameworks/Foundation.framework/Foundation", purego.RTLD_GLOBAL|purego.RTLD_NOW); err != nil {
		return fmt.Errorf("ocr: %w", err)
	}
	if _, err := purego.Dlopen("/System/Library/Frameworks/Vision.framework/Vision", purego.RTLD_GLOBAL|purego.RTLD_NOW); err != nil {
		return fmt.Errorf("ocr: %w", err)
	}

	msgSendAddr, err = purego.Dlsym(objcLib, "objc_msgSend")
	if err != nil {
		return fmt.Errorf("ocr: %w", err)
	}
	poolPush, err = purego.Dlsym(objcLib, "objc_autoreleasePoolPush")
	if err != nil {
		return fmt.Errorf("ocr: %w", err)
	}
	poolPop, err = purego.Dlsym(objcLib, "objc_autoreleasePoolPop")
	if err != nil {
		return fmt.Errorf("ocr: %w", err)
	}

	purego.RegisterLibFunc(&cgColorSpaceCreateDeviceRGB, cgLib, "CGColorSpaceCreateDeviceRGB")
	purego.RegisterLibFunc(&cgColorSpaceRelease, cgLib, "CGColorSpaceRelease")
	purego.RegisterLibFunc(&cgDataProviderCreateWithData, cgLib, "CGDataProviderCreateWithData")
	purego.RegisterLibFunc(&cgDataProviderRelease, cgLib, "CGDataProviderRelease")
	purego.RegisterLibFunc(&cgImageCreate, cgLib, "CGImageCreate")
	purego.RegisterLibFunc(&cgImageRelease, cgLib, "CGImageRelease")
	purego.RegisterFunc(&msgFloat, msgSendAddr)

	if objc.GetClass("VNRecognizeTextRequest") == 0 || objc.GetClass("VNImageRequestHandler") == 0 {
		return errors.New("ocr: Vision framework is not available")
	}
	return nil
}

func Available() bool { return load() == nil }

func selector(name string) objc.SEL {
	selMu.RLock()
	s, ok := selCache[name]
	selMu.RUnlock()
	if ok {
		return s
	}
	s = objc.RegisterName(name)
	selMu.Lock()
	selCache[name] = s
	selMu.Unlock()
	return s
}

func class(name string) objc.ID {
	selMu.RLock()
	c, ok := clsCache[name]
	selMu.RUnlock()
	if ok {
		return c
	}
	c = objc.ID(objc.GetClass(name))
	selMu.Lock()
	clsCache[name] = c
	selMu.Unlock()
	return c
}

//go:uintptrescapes
func send(obj objc.ID, name string, args ...uintptr) objc.ID {
	var a [12]uintptr
	a[0], a[1] = uintptr(obj), uintptr(selector(name))
	n := copy(a[2:], args)
	r, _, _ := purego.SyscallN(msgSendAddr, a[:n+2]...)
	return objc.ID(r)
}

//go:uintptrescapes
func sendBool(obj objc.ID, name string, args ...uintptr) bool {
	return byte(send(obj, name, args...)) != 0
}

func sendInt(obj objc.ID, name string, args ...uintptr) int {
	return int(send(obj, name, args...))
}

func newString(s string) objc.ID {
	b := unsafe.StringData(s)
	str := send(send(class("NSString"), "alloc"), "initWithBytes:length:encoding:",
		uintptr(unsafe.Pointer(b)), uintptr(len(s)), nsUTF8StringEncoding)
	runtime.KeepAlive(s)
	return str
}

func goString(str objc.ID) string {
	if str == 0 {
		return ""
	}
	p := send(str, "UTF8String")
	if p == 0 {
		return ""
	}
	n := sendInt(str, "lengthOfBytesUsingEncoding:", nsUTF8StringEncoding)
	if n <= 0 {
		return ""
	}
	return string(unsafe.Slice(*(**byte)(unsafe.Pointer(&p)), n))
}

func newArray(items []objc.ID) objc.ID {
	arr := send(class("NSMutableArray"), "arrayWithCapacity:", uintptr(len(items)))
	for _, it := range items {
		send(arr, "addObject:", uintptr(it))
	}
	return arr
}

func nsErrorString(err objc.ID) string {
	if err == 0 {
		return "unknown error"
	}
	if s := goString(send(err, "localizedDescription")); s != "" {
		return s
	}
	return "unknown error"
}

func Recognize(ctx context.Context, img *image.RGBA, languages []string) ([]Line, error) {
	return RecognizeWithOptions(ctx, img, Options{Languages: languages})
}

func RecognizeWithOptions(ctx context.Context, img *image.RGBA, opt Options) ([]Line, error) {
	if img == nil || img.Rect.Empty() {
		return nil, errors.New("ocr: empty image")
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	off := img.PixOffset(img.Rect.Min.X, img.Rect.Min.Y)
	pix := img.Pix[off:]
	lines, err := recognizeRGBA(ctx, pix, w, h, img.Stride, img.Rect.Min, opt, -1)
	runtime.KeepAlive(img)
	return lines, err
}

func RecognizeEncoded(ctx context.Context, data []byte, imgW, imgH int, opt Options) ([]Line, error) {
	return recognizeEncoded(ctx, data, imgW, imgH, opt, -1)
}

func recognizeRGBA(ctx context.Context, pix []byte, w, h, stride int, off image.Point, opt Options, devIdx int) ([]Line, error) {
	if err := checkContext(ctx); err != nil {
		return nil, err
	}
	if err := load(); err != nil {
		return nil, err
	}
	if w <= 0 || h <= 0 || stride < w*4 || len(pix) < (h-1)*stride+w*4 {
		return nil, errors.New("ocr: empty image")
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	pool, _, _ := purego.SyscallN(poolPush)
	defer purego.SyscallN(poolPop, pool)

	space := cgColorSpaceCreateDeviceRGB()
	if space == 0 {
		return nil, errors.New("ocr: cannot create color space")
	}
	defer cgColorSpaceRelease(space)

	size := (h-1)*stride + w*4
	defer runtime.KeepAlive(pix)
	provider := cgDataProviderCreateWithData(nil, unsafe.Pointer(&pix[0]), uintptr(size), 0)
	if provider == 0 {
		return nil, errors.New("ocr: cannot create data provider")
	}
	defer cgDataProviderRelease(provider)

	cgImage := cgImageCreate(
		uintptr(w), uintptr(h), 8, 32, uintptr(stride), space,
		kCGImageAlphaPremultipliedLast|kCGBitmapByteOrder32Big,
		provider, nil, false, 0,
	)
	if cgImage == 0 {
		return nil, errors.New("ocr: cannot create CGImage")
	}
	defer cgImageRelease(cgImage)

	options := send(class("NSDictionary"), "dictionary")
	handler := send(send(class("VNImageRequestHandler"), "alloc"), "initWithCGImage:options:",
		uintptr(cgImage), uintptr(options))
	if handler == 0 {
		return nil, errors.New("ocr: cannot create image request handler")
	}
	defer send(handler, "release")

	return performTextRequest(ctx, handler, w, h, off, opt, devIdx)
}

func recognizeEncoded(ctx context.Context, data []byte, imgW, imgH int, opt Options, devIdx int) ([]Line, error) {
	if err := checkContext(ctx); err != nil {
		return nil, err
	}
	if err := load(); err != nil {
		return nil, err
	}
	if len(data) == 0 || imgW <= 0 || imgH <= 0 {
		return nil, errors.New("ocr: empty image")
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	pool, _, _ := purego.SyscallN(poolPush)
	defer purego.SyscallN(poolPop, pool)

	defer runtime.KeepAlive(data)
	nsData := send(class("NSData"), "dataWithBytesNoCopy:length:freeWhenDone:",
		uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), 0)
	if nsData == 0 {
		return nil, errors.New("ocr: cannot create NSData")
	}

	options := send(class("NSDictionary"), "dictionary")
	handler := send(send(class("VNImageRequestHandler"), "alloc"), "initWithData:options:",
		uintptr(nsData), uintptr(options))
	if handler == 0 {
		return nil, errors.New("ocr: cannot create image request handler")
	}
	defer send(handler, "release")

	return performTextRequest(ctx, handler, imgW, imgH, image.Point{}, opt, devIdx)
}

func performTextRequest(ctx context.Context, handler objc.ID, w, h int, off image.Point, opt Options, devIdx int) ([]Line, error) {
	request := send(send(class("VNRecognizeTextRequest"), "alloc"), "init")
	if request == 0 {
		return nil, errors.New("ocr: cannot create text recognition request")
	}
	defer send(request, "release")

	level := uintptr(vnRequestTextRecognitionLevelAccurate)
	if opt.Level == LevelFast {
		level = vnRequestTextRecognitionLevelFast
	}
	send(request, "setRecognitionLevel:", level)
	send(request, "setUsesLanguageCorrection:", 0)

	if dev, stageKey := cachedComputeDevice(request, devIdx); dev != 0 {
		send(request, "setComputeDevice:forComputeStage:", uintptr(dev), uintptr(stageKey))
	}

	if len(opt.Languages) == 0 {
		if respondsTo(request, "setAutomaticallyDetectsLanguage:") {
			send(request, "setAutomaticallyDetectsLanguage:", 1)
		} else {
			setLanguages(request, defaultLanguages)
		}
	} else {
		setLanguages(request, opt.Languages)
	}

	if err := checkContext(ctx); err != nil {
		return nil, err
	}

	var nsErr objc.ID
	if !sendBool(handler, "performRequests:error:", uintptr(newArray([]objc.ID{request})), uintptr(unsafe.Pointer(&nsErr))) {
		return nil, fmt.Errorf("ocr: Vision request failed: %s", nsErrorString(nsErr))
	}

	results := send(request, "results")
	n := sendInt(results, "count")
	lines := make([]Line, 0, n)
	for i := 0; i < n; i++ {
		if err := checkContext(ctx); err != nil {
			return nil, err
		}
		obs := send(results, "objectAtIndex:", uintptr(i))
		if obs == 0 {
			continue
		}
		cands := send(obs, "topCandidates:", 1)
		if cands == 0 || sendInt(cands, "count") == 0 {
			continue
		}
		cand := send(cands, "objectAtIndex:", 0)
		if cand == 0 {
			continue
		}
		text := goString(send(cand, "string"))
		if text == "" {
			continue
		}
		line := Line{
			Text:       text,
			Confidence: msgFloat(cand, selector("confidence")),
			Bounds:     pixelRect(objcSendRect(obs, "boundingBox"), w, h, off),
		}
		line.Words = words(cand, text, line.Bounds, w, h, off)
		lines = append(lines, line)
	}

	sortLines(lines)
	return lines, nil
}

func respondsTo(obj objc.ID, name string) bool {
	return obj != 0 && sendBool(obj, "respondsToSelector:", uintptr(selector(name)))
}

func cachedComputeDevice(request objc.ID, devIdx int) (objc.ID, objc.ID) {
	if devIdx < 0 {
		return 0, 0
	}
	computeDevOnce.Do(func() {
		if !respondsTo(request, "supportedComputeStageDevicesAndReturnError:") ||
			!respondsTo(request, "setComputeDevice:forComputeStage:") {
			return
		}
		var devErr objc.ID
		devsDict := send(request, "supportedComputeStageDevicesAndReturnError:", uintptr(unsafe.Pointer(&devErr)))
		if devsDict == 0 {
			return
		}
		stageKey := newString("VNComputeStageMain")
		devsArr := send(devsDict, "objectForKey:", uintptr(stageKey))
		if devsArr == 0 {
			send(stageKey, "release")
			return
		}
		cnt := sendInt(devsArr, "count")
		if cnt <= 0 {
			send(stageKey, "release")
			return
		}
		devs := make([]objc.ID, 0, cnt)
		for i := 0; i < cnt; i++ {
			dev := send(devsArr, "objectAtIndex:", uintptr(i))
			if dev != 0 {
				send(dev, "retain")
			}
			devs = append(devs, dev)
		}
		computeStageKey = stageKey
		computeDevices = devs
	})
	if computeStageKey == 0 || devIdx >= len(computeDevices) {
		return 0, 0
	}
	return computeDevices[devIdx], computeStageKey
}

func setLanguages(request objc.ID, langs []string) {
	ids := make([]objc.ID, len(langs))
	for i, l := range langs {
		ids[i] = newString(l)
	}
	arr := newArray(ids)
	for _, id := range ids {
		send(id, "release")
	}
	send(request, "setRecognitionLanguages:", uintptr(arr))
}

func objcSendRect(obj objc.ID, name string) cgRect {
	return objc.Send[cgRect](obj, selector(name))
}

func pixelRect(r cgRect, w, h int, off image.Point) image.Rectangle {
	fw, fh := float64(w), float64(h)
	x0 := int(math.Round(r.X * fw))
	x1 := int(math.Round((r.X + r.Width) * fw))
	y0 := int(math.Round((1 - r.Y - r.Height) * fh))
	y1 := int(math.Round((1 - r.Y) * fh))
	return image.Rect(x0, y0, x1, y1).Add(off)
}

type wordSpan struct {
	text  string
	loc   uintptr
	size  uintptr
	isCJK bool
}

func words(cand objc.ID, text string, line image.Rectangle, w, h int, off image.Point) []Word {
	spans := splitWords(text)
	if len(spans) == 0 {
		return nil
	}
	total := spans[len(spans)-1].loc + spans[len(spans)-1].size
	out := make([]Word, 0, len(spans))
	for _, sp := range spans {
		var b image.Rectangle
		if len(spans) == 1 && sp.loc == 0 && sp.size == total {
			b = line
		} else {
			b = wordRect(cand, sp, total, line, w, h, off)
		}
		if sp.isCJK {
			runes := []rune(sp.text)
			n := len(runes)
			if n <= 1 {
				out = append(out, Word{Text: sp.text, Bounds: b})
				continue
			}
			wid := b.Dx()
			for i, r := range runes {
				x0 := b.Min.X + (wid*i)/n
				x1 := b.Min.X + (wid*(i+1))/n
				if x1 <= x0 {
					x1 = x0 + 1
				}
				out = append(out, Word{
					Text:   string(r),
					Bounds: image.Rect(x0, b.Min.Y, x1, b.Max.Y),
				})
			}
			continue
		}
		out = append(out, Word{Text: sp.text, Bounds: b})
	}
	return out
}

func wordRect(cand objc.ID, sp wordSpan, total uintptr, line image.Rectangle, w, h int, off image.Point) image.Rectangle {
	var nsErr objc.ID
	r := objc.Send[cgRect](cand, selector("boundingBoxForRange:error:"),
		nsRange{Location: sp.loc, Length: sp.size}, &nsErr)
	if nsErr == 0 && r.Width > 0 && r.Height > 0 {
		return pixelRect(r, w, h, off)
	}
	if total == 0 {
		return line
	}
	wid := line.Dx()
	x0 := line.Min.X + int(float64(wid)*float64(sp.loc)/float64(total))
	x1 := line.Min.X + int(float64(wid)*float64(sp.loc+sp.size)/float64(total))
	return image.Rect(x0, line.Min.Y, x1, line.Max.Y)
}

func splitWords(s string) []wordSpan {
	var out []wordSpan
	u := 0
	start := -1
	loc, size := 0, 0
	curCJK := false
	flush := func(end int) {
		if start >= 0 {
			out = append(out, wordSpan{s[start:end], uintptr(loc), uintptr(size), curCJK})
		}
		start, size = -1, 0
		curCJK = false
	}
	for i, r := range s {
		n := utf16.RuneLen(r)
		if n <= 0 {
			n = 1
		}
		switch {
		case isCJK(r):
			if start >= 0 && !curCJK {
				flush(i)
			}
			if start < 0 {
				start, loc, curCJK = i, u, true
			}
			size += n
		case unicode.IsSpace(r):
			flush(i)
		default:
			if start >= 0 && curCJK {
				flush(i)
			}
			if start < 0 {
				start, loc, curCJK = i, u, false
			}
			size += n
		}
		u += n
	}
	flush(len(s))
	return out
}

func isCJK(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
}

func sortLines(lines []Line) {
	sort.SliceStable(lines, func(i, j int) bool {
		a, b := lines[i].Bounds, lines[j].Bounds
		half := min(a.Dy(), b.Dy()) / 2
		if abs(a.Min.Y-b.Min.Y) <= half {
			return a.Min.X < b.Min.X
		}
		return a.Min.Y < b.Min.Y
	})
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
