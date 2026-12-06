package onnx

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// Verified OrtApi function-pointer table indices (ONNX Runtime C API v18-v20+,
// ABI-frozen across ORT 1.18..1.32+).
const (
	ortAPIVersion = 18

	ortLoggingLevelWarning = 2
	ortEnableAll           = 99

	ortAllocatorDevice = 0 // OrtDeviceAllocator
	ortMemTypeDefault  = 0 // OrtMemTypeDefault

	ortTensorDataTypeFloat = 1 // ONNX_TENSOR_ELEMENT_DATA_TYPE_FLOAT

	slotGetErrorMessage                   = 2
	slotCreateEnv                         = 3
	slotCreateSessionFromArray            = 8
	slotRun                               = 9
	slotCreateSessionOptions              = 10
	slotDisableCpuMemArena                = 19
	slotSetSessionGraphOptimizationLevel  = 23
	slotSetIntraOpNumThreads              = 24
	slotSetInterOpNumThreads              = 25
	slotSessionGetInputName               = 36
	slotSessionGetOutputName              = 37
	slotCreateTensorWithDataAsOrtValue    = 49
	slotGetTensorMutableData              = 51
	slotGetTensorElementType              = 60
	slotGetDimensionsCount                = 61
	slotGetDimensions                     = 62
	slotGetTensorTypeAndShape             = 65
	slotCreateCpuMemoryInfo               = 69
	slotAllocatorFree                     = 76
	slotGetAllocatorWithDefaultOptions    = 78
	slotReleaseEnv                        = 92
	slotReleaseStatus                     = 93
	slotReleaseMemoryInfo                 = 94
	slotReleaseSession                    = 95
	slotReleaseValue                      = 96
	slotReleaseTensorTypeAndShapeInfo     = 99
	slotReleaseSessionOptions             = 100
	slotSessionGetModelMetadata           = 111
	slotModelMetadataLookupCustomMetadata = 116
	slotReleaseModelMetadata              = 118
)

type ortApiBase struct {
	GetApi           uintptr
	GetVersionString uintptr
}

// Runtime wraps a dynamically loaded ONNX Runtime C API instance via purego
// (zero CGO, compatible with mygo builds across macOS, Linux, and Windows).
type Runtime struct {
	libHandle uintptr
	api       *[128]uintptr
	env       uintptr
	memInfo   uintptr
	allocator uintptr
	version   string
	closeOnce sync.Once
}

func OpenRuntime(libPath string) (*Runtime, error) {
	handle, sym, err := openORTLibrary(libPath)
	if err != nil {
		return nil, err
	}
	basePtr, _, _ := purego.SyscallN(sym)
	if basePtr == 0 {
		return nil, errors.New("onnx: OrtGetApiBase returned nil")
	}
	base := (*ortApiBase)(cPtr(basePtr))
	verPtr, _, _ := purego.SyscallN(base.GetVersionString)
	version := cStringGo(verPtr)

	apiPtr, _, _ := purego.SyscallN(base.GetApi, uintptr(ortAPIVersion))
	if apiPtr == 0 {
		return nil, fmt.Errorf("onnx: OrtApi version %d not supported by runtime %s", ortAPIVersion, version)
	}
	rt := &Runtime{
		libHandle: handle,
		api:       (*[128]uintptr)(cPtr(apiPtr)),
		version:   version,
	}

	logID := cStringBytes("gotero-ocr")
	var env uintptr
	status := rt.call(slotCreateEnv, ortLoggingLevelWarning, uintptr(unsafe.Pointer(&logID[0])), uintptr(unsafe.Pointer(&env)))
	runtime.KeepAlive(logID)
	if err := rt.checkStatus(status); err != nil {
		return nil, fmt.Errorf("onnx: CreateEnv: %w", err)
	}
	rt.env = env

	var memInfo uintptr
	status = rt.call(slotCreateCpuMemoryInfo, ortAllocatorDevice, ortMemTypeDefault, uintptr(unsafe.Pointer(&memInfo)))
	if err := rt.checkStatus(status); err != nil {
		rt.Close()
		return nil, fmt.Errorf("onnx: CreateCpuMemoryInfo: %w", err)
	}
	rt.memInfo = memInfo

	var alloc uintptr
	status = rt.call(slotGetAllocatorWithDefaultOptions, uintptr(unsafe.Pointer(&alloc)))
	if err := rt.checkStatus(status); err != nil {
		rt.Close()
		return nil, fmt.Errorf("onnx: GetAllocatorWithDefaultOptions: %w", err)
	}
	rt.allocator = alloc
	return rt, nil
}

func (r *Runtime) Version() string { return r.version }

func (r *Runtime) Close() {
	r.closeOnce.Do(func() {
		if r.memInfo != 0 {
			r.call(slotReleaseMemoryInfo, r.memInfo)
			r.memInfo = 0
		}
		if r.env != 0 {
			r.call(slotReleaseEnv, r.env)
			r.env = 0
		}
	})
}

//go:uintptrescapes
func (r *Runtime) call(slot int, args ...uintptr) uintptr {
	ret, _, _ := purego.SyscallN(r.api[slot], args...)
	return ret
}

func (r *Runtime) checkStatus(status uintptr) error {
	if status == 0 {
		return nil
	}
	msgPtr := r.call(slotGetErrorMessage, status)
	msg := cStringGo(msgPtr)
	r.call(slotReleaseStatus, status)
	if msg == "" {
		msg = "unknown onnxruntime error"
	}
	return errors.New(msg)
}

// Session wraps a single thread-safe OrtSession loaded from in-memory model bytes.
type Session struct {
	rt         *Runtime
	sess       uintptr
	inputName  string
	outputName string
	inNameBuf  []byte
	outNameBuf []byte
	closeOnce  sync.Once
}

func (r *Runtime) NewSessionFromFile(modelPath string, intraThreads int) (*Session, error) {
	return r.NewSessionFromFileOptions(modelPath, intraThreads, false)
}

// NewSessionFromFileOptions loads an ONNX model from disk and optionally tries
// Apple CoreML Execution Provider on macOS (falling back cleanly to CPU EP).
func (r *Runtime) NewSessionFromFileOptions(modelPath string, intraThreads int, tryCoreML bool) (*Session, error) {
	data, err := os.ReadFile(modelPath)
	if err != nil {
		return nil, err
	}
	return r.newSessionFromBytesOptions(data, intraThreads, tryCoreML)
}

func (r *Runtime) NewSessionFromBytes(modelData []byte, intraThreads int) (*Session, error) {
	return r.newSessionFromBytesOptions(modelData, intraThreads, false)
}

func (r *Runtime) newSessionFromBytesOptions(modelData []byte, intraThreads int, tryCoreML bool) (*Session, error) {
	if len(modelData) == 0 {
		return nil, errors.New("onnx: empty model data")
	}
	if intraThreads <= 0 {
		intraThreads = runtime.NumCPU()
		if intraThreads > 4 {
			intraThreads = 4
		}
	}

	var opts uintptr
	if err := r.checkStatus(r.call(slotCreateSessionOptions, uintptr(unsafe.Pointer(&opts)))); err != nil {
		return nil, fmt.Errorf("onnx: CreateSessionOptions: %w", err)
	}
	defer r.call(slotReleaseSessionOptions, opts)

	_ = r.checkStatus(r.call(slotSetSessionGraphOptimizationLevel, opts, ortEnableAll))
	_ = r.checkStatus(r.call(slotSetIntraOpNumThreads, opts, uintptr(intraThreads)))
	_ = r.checkStatus(r.call(slotSetInterOpNumThreads, opts, 1))
	// Disable CPU memory arena per ADR-0006 so RSS does not ratchet up to the
	// historical maximum input size across variable-width recognition batches.
	_ = r.checkStatus(r.call(slotDisableCpuMemArena, opts))

	if tryCoreML && runtime.GOOS == "darwin" {
		if sym, ok := lookupORTSymbol(r.libHandle, "OrtSessionOptionsAppendExecutionProvider_CoreML"); ok {
			// Best-effort: CoreML EP accelerates static/compatible ops on Apple Silicon ANE/GPU.
			// Ignore status error and keep CPU EP if model/host rejects CoreML.
			if status, _, _ := purego.SyscallN(sym, opts, 0); status != 0 {
				r.call(slotReleaseStatus, status)
			}
		}
	}

	var sess uintptr
	status := r.call(
		slotCreateSessionFromArray,
		r.env,
		uintptr(unsafe.Pointer(&modelData[0])),
		uintptr(len(modelData)),
		opts,
		uintptr(unsafe.Pointer(&sess)),
	)
	runtime.KeepAlive(modelData)
	if err := r.checkStatus(status); err != nil {
		return nil, fmt.Errorf("onnx: CreateSessionFromArray: %w", err)
	}

	s := &Session{rt: r, sess: sess}
	inName, err := s.ioName(slotSessionGetInputName, 0)
	if err != nil {
		s.Close()
		return nil, err
	}
	outName, err := s.ioName(slotSessionGetOutputName, 0)
	if err != nil {
		s.Close()
		return nil, err
	}
	s.inputName = inName
	s.outputName = outName
	s.inNameBuf = cStringBytes(inName)
	s.outNameBuf = cStringBytes(outName)
	return s, nil
}

func (s *Session) Close() {
	s.closeOnce.Do(func() {
		if s.sess != 0 {
			s.rt.call(slotReleaseSession, s.sess)
			s.sess = 0
		}
	})
}

func (s *Session) ioName(slot int, idx uintptr) (string, error) {
	var ptr uintptr
	status := s.rt.call(slot, s.sess, idx, s.rt.allocator, uintptr(unsafe.Pointer(&ptr)))
	if err := s.rt.checkStatus(status); err != nil {
		return "", err
	}
	defer s.rt.call(slotAllocatorFree, s.rt.allocator, ptr)
	return cStringGo(ptr), nil
}

// CustomMetadata reads a string value from the ONNX model's custom metadata map
// (used by RapidOCR PP-OCRv4/v5/v6 models to embed the character dictionary).
func (s *Session) CustomMetadata(key string) (string, bool, error) {
	var meta uintptr
	if err := s.rt.checkStatus(s.rt.call(slotSessionGetModelMetadata, s.sess, uintptr(unsafe.Pointer(&meta)))); err != nil {
		return "", false, err
	}
	defer s.rt.call(slotReleaseModelMetadata, meta)

	keyBuf := cStringBytes(key)
	var valPtr uintptr
	status := s.rt.call(
		slotModelMetadataLookupCustomMetadata,
		meta,
		s.rt.allocator,
		uintptr(unsafe.Pointer(&keyBuf[0])),
		uintptr(unsafe.Pointer(&valPtr)),
	)
	runtime.KeepAlive(keyBuf)
	if err := s.rt.checkStatus(status); err != nil {
		return "", false, err
	}
	if valPtr == 0 {
		return "", false, nil
	}
	defer s.rt.call(slotAllocatorFree, s.rt.allocator, valPtr)
	return cStringGo(valPtr), true, nil
}

// RunFloat32 executes a single-input, single-output float32 inference call.
// OrtSession.Run is thread-safe and may be called concurrently from multiple goroutines.
func (s *Session) RunFloat32(input []float32, shape []int64) ([]float32, []int64, error) {
	if len(input) == 0 || len(shape) == 0 {
		return nil, nil, errors.New("onnx: empty tensor")
	}

	var inVal uintptr
	status := s.rt.call(
		slotCreateTensorWithDataAsOrtValue,
		s.rt.memInfo,
		uintptr(unsafe.Pointer(&input[0])),
		uintptr(len(input)*4),
		uintptr(unsafe.Pointer(&shape[0])),
		uintptr(len(shape)),
		ortTensorDataTypeFloat,
		uintptr(unsafe.Pointer(&inVal)),
	)
	if err := s.rt.checkStatus(status); err != nil {
		runtime.KeepAlive(input)
		runtime.KeepAlive(shape)
		return nil, nil, fmt.Errorf("onnx: CreateTensor: %w", err)
	}
	defer s.rt.call(slotReleaseValue, inVal)

	inNames := [1]uintptr{uintptr(unsafe.Pointer(&s.inNameBuf[0]))}
	inVals := [1]uintptr{inVal}
	outNames := [1]uintptr{uintptr(unsafe.Pointer(&s.outNameBuf[0]))}
	var outVals [1]uintptr

	status = s.rt.call(
		slotRun,
		s.sess,
		0, // default OrtRunOptions
		uintptr(unsafe.Pointer(&inNames[0])),
		uintptr(unsafe.Pointer(&inVals[0])),
		1,
		uintptr(unsafe.Pointer(&outNames[0])),
		1,
		uintptr(unsafe.Pointer(&outVals[0])),
	)
	runtime.KeepAlive(input)
	runtime.KeepAlive(shape)
	runtime.KeepAlive(inNames)
	runtime.KeepAlive(inVals)
	runtime.KeepAlive(outNames)
	if err := s.rt.checkStatus(status); err != nil {
		return nil, nil, fmt.Errorf("onnx: Run: %w", err)
	}
	outVal := outVals[0]
	defer s.rt.call(slotReleaseValue, outVal)

	var shapeInfo uintptr
	if err := s.rt.checkStatus(s.rt.call(slotGetTensorTypeAndShape, outVal, uintptr(unsafe.Pointer(&shapeInfo)))); err != nil {
		return nil, nil, fmt.Errorf("onnx: GetTensorTypeAndShape: %w", err)
	}
	defer s.rt.call(slotReleaseTensorTypeAndShapeInfo, shapeInfo)

	var elemType int32
	if err := s.rt.checkStatus(s.rt.call(slotGetTensorElementType, shapeInfo, uintptr(unsafe.Pointer(&elemType)))); err != nil {
		return nil, nil, fmt.Errorf("onnx: GetTensorElementType: %w", err)
	}
	if elemType != ortTensorDataTypeFloat {
		return nil, nil, fmt.Errorf("onnx: unexpected output tensor element type %d (want float32)", elemType)
	}

	var ndims uintptr
	if err := s.rt.checkStatus(s.rt.call(slotGetDimensionsCount, shapeInfo, uintptr(unsafe.Pointer(&ndims)))); err != nil {
		return nil, nil, fmt.Errorf("onnx: GetDimensionsCount: %w", err)
	}
	outShape := make([]int64, ndims)
	if ndims > 0 {
		if err := s.rt.checkStatus(s.rt.call(slotGetDimensions, shapeInfo, uintptr(unsafe.Pointer(&outShape[0])), ndims)); err != nil {
			return nil, nil, fmt.Errorf("onnx: GetDimensions: %w", err)
		}
	}

	totalElems := int64(1)
	for _, d := range outShape {
		if d <= 0 {
			return nil, outShape, nil
		}
		totalElems *= d
	}

	var dataPtr uintptr
	if err := s.rt.checkStatus(s.rt.call(slotGetTensorMutableData, outVal, uintptr(unsafe.Pointer(&dataPtr)))); err != nil {
		return nil, nil, fmt.Errorf("onnx: GetTensorMutableData: %w", err)
	}
	if dataPtr == 0 {
		return nil, outShape, nil
	}

	raw := unsafe.Slice((*float32)(cPtr(dataPtr)), totalElems)
	out := make([]float32, totalElems)
	copy(out, raw)
	return out, outShape, nil
}

func cPtr(p uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&p))
}

func cStringBytes(s string) []byte {
	b := make([]byte, len(s)+1)
	copy(b, s)
	return b
}

func cStringGo(p uintptr) string {
	if p == 0 {
		return ""
	}
	const maxLen = 16 << 20 // 16 MiB safety cap (character dict metadata can be ~100 KB)
	base := (*byte)(cPtr(p))
	slice := unsafe.Slice(base, maxLen)
	for i := 0; i < maxLen; i++ {
		if slice[i] == 0 {
			return string(slice[:i])
		}
	}
	return string(slice)
}
