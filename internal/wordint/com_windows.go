//go:build windows

package wordint

import (
	"errors"
	"fmt"
	"math"
	"runtime"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

var (
	ErrAutomationDenied  = errors.New("wordint: 没有权限自动操作 Word")
	ErrArchMismatch      = errors.New("wordint: Word 的位数和 Gotero 不匹配")
	ErrWordNotRunning    = errors.New("wordint: Word 没有运行")
	ErrNoDocument        = errors.New("wordint: Word 里没有打开的文档")
	ErrDocumentReadOnly  = errors.New("wordint: 文档是只读的")
	ErrDocumentProtected = errors.New("wordint: 文档受保护，改不了内容")
	ErrMacrosDisabled    = errors.New("wordint: Word 禁用了宏，插件没法运行")
	ErrWordNotInstalled  = errors.New("wordint: 没有装 Word")

	errClosed    = errors.New("wordint: document or field is closed")
	errFieldType = errors.New("wordint: field belongs to another implementation")

	errComClassNotRegistered = errors.New("wordint: 没有注册 Word 的 COM 类")
	errNoActiveDocument      = errors.New("wordint: Word 里没有打开的文档")
)

const (
	hresultOK                = 0x00000000
	hresultFalse             = 0x00000001
	regdbEClassNotRegistered = 0x80040154
	coEClassString           = 0x800401F3
	mkEUnavailable           = 0x800401E3
	eAccessDenied            = 0x80070005
	rpcEChangedMode          = 0x80010106
	dispEUnknownName         = 0x80020006
	dispEMemberNotFound      = 0x80020003
	dispEXcepInfo            = 0x80020009
	dispEParamNotFound       = 0x80020004
	coinitApartmentThreaded  = 0x2
)

var (
	modOle32    = syscall.NewLazyDLL("ole32.dll")
	modOleAut32 = syscall.NewLazyDLL("oleaut32.dll")
	modUser32   = syscall.NewLazyDLL("user32.dll")

	procCoInitializeEx  = modOle32.NewProc("CoInitializeEx")
	procCoUninitialize  = modOle32.NewProc("CoUninitialize")
	procCLSIDFromProgID = modOle32.NewProc("CLSIDFromProgID")
	procGetActiveObject = modOleAut32.NewProc("GetActiveObject")
	procSysAllocString  = modOleAut32.NewProc("SysAllocString")
	procSysFreeString   = modOleAut32.NewProc("SysFreeString")
	procSysStringLen    = modOleAut32.NewProc("SysStringLen")
	procVariantClear    = modOleAut32.NewProc("VariantClear")
	procMessageBoxW     = modUser32.NewProc("MessageBoxW")
	procFindWindowW     = modUser32.NewProc("FindWindowW")
)

type guid struct {
	data1 uint32
	data2 uint16
	data3 uint16
	data4 [8]byte
}

var iidDispatch = guid{0x00020400, 0, 0, [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}}

type iUnknownVtbl struct {
	queryInterface uintptr
	addRef         uintptr
	release        uintptr
}

type iUnknownObj struct {
	vtbl *iUnknownVtbl
}

type iDispatchVtbl struct {
	queryInterface   uintptr
	addRef           uintptr
	release          uintptr
	getTypeInfoCount uintptr
	getTypeInfo      uintptr
	getIDsOfNames    uintptr
	invoke           uintptr
}

type iDispatchObj struct {
	vtbl *iDispatchVtbl
}

const (
	vtEmpty    = 0
	vtNull     = 1
	vtI2       = 2
	vtI4       = 3
	vtR4       = 4
	vtR8       = 5
	vtBstr     = 8
	vtDispatch = 9
	vtError    = 10
	vtBool     = 11
	vtVariant  = 12
	vtUI4      = 19

	dispatchMethod = 0x1
	dispatchGet    = 0x2
	dispatchPut    = 0x4

	dispidPropertyPut = -3
)

type variant struct {
	vt   uint16
	r1   uint16
	r2   uint16
	r3   uint16
	val  uintptr
	val2 uintptr
}

type dispParams struct {
	args       *variant
	named      *int32
	argCount   uint32
	namedCount uint32
}

type excepInfo struct {
	code        uint16
	reserved    uint16
	source      uintptr
	description uintptr
	helpFile    uintptr
	helpContext uint32
	pad0        uint32
	reserved2   uintptr
	deferred    uintptr
	scode       int32
	pad1        int32
}

type comError struct {
	op   string
	hr   uint32
	text string
}

func (e *comError) Error() string {
	if e.text != "" {
		return fmt.Sprintf("wordint: %s：%s（0x%08X）", e.op, e.text, e.hr)
	}
	return fmt.Sprintf("wordint: %s 失败（0x%08X）", e.op, e.hr)
}

func uintptrPointer(p uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&p))
}

func comFailed(hr uintptr) bool {
	return int32(uint32(hr)) < 0
}

func bstrOf(s string) uintptr {
	if s == "" {
		return 0
	}
	u := utf16.Encode([]rune(s))
	buf := make([]uint16, len(u)+1)
	copy(buf, u)
	p, _, _ := procSysAllocString.Call(uintptr(unsafe.Pointer(&buf[0])))
	runtime.KeepAlive(buf)
	return p
}

func goStringOfBstr(p uintptr) string {
	if p == 0 {
		return ""
	}
	n, _, _ := procSysStringLen.Call(p)
	if n == 0 {
		return ""
	}
	buf := unsafe.Slice((*uint16)(uintptrPointer(p)), int(n))
	return string(utf16.Decode(buf))
}

func vString(s string) variant {
	return variant{vt: vtBstr, val: bstrOf(s)}
}

func vInt(v int32) variant {
	return variant{vt: vtI4, val: uintptr(int64(v))}
}

func vBool(v bool) variant {
	if v {
		return variant{vt: vtBool, val: 0xFFFF}
	}
	return variant{vt: vtBool, val: 0}
}

func vShort(v int32) variant {
	return variant{vt: vtI2, val: uintptr(int64(int16(v)))}
}

func vFloat(v float64) variant {
	return variant{vt: vtR8, val: uintptr(*(*uint64)(unsafe.Pointer(&v)))}
}

func vObject(o *comObject) variant {
	if o == nil || o.p == nil {
		return variant{vt: vtDispatch, val: 0}
	}
	return variant{vt: vtDispatch, val: uintptr(unsafe.Pointer(o.p))}
}

func vMissing() variant {
	return variant{vt: vtError, val: uintptr(dispEParamNotFound)}
}

func (v *variant) clear() {
	procVariantClear.Call(uintptr(unsafe.Pointer(v)))
}

func (v *variant) text() string {
	s := goStringOfBstr(v.val)
	v.clear()
	return s
}

func (v *variant) number() int32 {
	switch v.vt {
	case vtI4, vtI2, vtUI4:
		n := int32(v.val)
		v.clear()
		return n
	case vtR4:
		f := float32(math.Float32frombits(uint32(v.val)))
		v.clear()
		return int32(f)
	case vtR8:
		f := math.Float64frombits(uint64(v.val))
		v.clear()
		return int32(f)
	case vtBool:
		b := v.val != 0
		v.clear()
		if b {
			return 1
		}
		return 0
	}
	v.clear()
	return 0
}

func (v *variant) boolean() bool {
	switch v.vt {
	case vtBool:
		b := v.val != 0
		v.clear()
		return b
	case vtI4, vtI2:
		n := v.val != 0
		v.clear()
		return n
	}
	v.clear()
	return false
}

func (v *variant) float() float64 {
	switch v.vt {
	case vtR8:
		f := math.Float64frombits(uint64(v.val))
		v.clear()
		return f
	case vtR4:
		f := float64(math.Float32frombits(uint32(v.val)))
		v.clear()
		return f
	case vtI4, vtI2:
		f := float64(int32(v.val))
		v.clear()
		return f
	}
	v.clear()
	return 0
}

func (v *variant) object() *comObject {
	if v.vt != vtDispatch && v.vt != vtVariant {
		v.clear()
		return nil
	}
	o := &comObject{p: (*iDispatchObj)(uintptrPointer(v.val))}
	v.vt = vtEmpty
	return o
}

type comObject struct {
	p *iDispatchObj
}

func (o *comObject) valid() bool {
	return o != nil && o.p != nil
}

func (o *comObject) release() {
	if !o.valid() {
		return
	}
	syscall.SyscallN(o.p.vtbl.release, uintptr(unsafe.Pointer(o.p)))
	o.p = nil
}

func (o *comObject) memberID(name string) (int32, error) {
	ptr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return 0, fmt.Errorf("wordint: 成员名 %q 无效", name)
	}
	var id int32
	hr, _, _ := syscall.SyscallN(o.p.vtbl.getIDsOfNames,
		uintptr(unsafe.Pointer(o.p)),
		0,
		uintptr(unsafe.Pointer(&ptr)),
		1,
		0,
		uintptr(unsafe.Pointer(&id)))
	runtime.KeepAlive(ptr)
	if comFailed(hr) {
		return 0, comMemberError(name, uint32(hr))
	}
	return id, nil
}

func comMemberError(name string, hr uint32) error {
	if hr == dispEUnknownName || hr == dispEMemberNotFound {
		return &comError{op: "查找成员 " + name, hr: hr, text: "这个版本的 Word 不支持该操作"}
	}
	return &comError{op: "查找成员 " + name, hr: hr}
}

func (o *comObject) invoke(name string, flags uint16, args []variant) (variant, error) {
	if !o.valid() {
		return variant{}, errClosed
	}
	id, err := o.memberID(name)
	if err != nil {
		return variant{}, err
	}
	rev := make([]variant, len(args))
	for i, a := range args {
		rev[len(args)-1-i] = a
	}
	dp := dispParams{}
	if len(rev) > 0 {
		dp.args = &rev[0]
		dp.argCount = uint32(len(rev))
	}
	var putID int32 = dispidPropertyPut
	if flags == dispatchPut {
		dp.named = &putID
		dp.namedCount = 1
	}
	var res variant
	var ei excepInfo
	var argErr uint32
	hr, _, _ := syscall.SyscallN(o.p.vtbl.invoke,
		uintptr(unsafe.Pointer(o.p)),
		uintptr(id),
		0,
		0,
		uintptr(flags),
		uintptr(unsafe.Pointer(&dp)),
		uintptr(unsafe.Pointer(&res)),
		uintptr(unsafe.Pointer(&ei)),
		uintptr(unsafe.Pointer(&argErr)))
	runtime.KeepAlive(rev)
	runtime.KeepAlive(&putID)
	if comFailed(hr) {
		return variant{}, comInvokeError(name, uint32(hr), &ei)
	}
	return res, nil
}

func comInvokeError(name string, hr uint32, ei *excepInfo) error {
	text := ""
	if ei != nil {
		if ei.description != 0 {
			text = goStringOfBstr(ei.description)
			procSysFreeString.Call(ei.description)
			ei.description = 0
		}
		if ei.source != 0 {
			procSysFreeString.Call(ei.source)
			ei.source = 0
		}
		if ei.helpFile != 0 {
			procSysFreeString.Call(ei.helpFile)
			ei.helpFile = 0
		}
	}
	lower := strings.ToLower(text)
	switch {
	case hr == mkEUnavailable:
		return ErrWordNotRunning
	case hr == eAccessDenied:
		return ErrAutomationDenied
	case ei != nil && (ei.code == 4248 || strings.Contains(lower, "no document is open") ||
		strings.Contains(text, "没有打开文档")):
		return ErrNoDocument
	case strings.Contains(lower, "protected") || strings.Contains(text, "保护"):
		return &comError{op: name, hr: hr, text: text}
	}
	return &comError{op: name, hr: hr, text: text}
}

func (o *comObject) get(name string, args ...variant) (variant, error) {
	return o.invoke(name, dispatchGet|dispatchMethod, args)
}

func (o *comObject) call(name string, args ...variant) (variant, error) {
	return o.invoke(name, dispatchMethod|dispatchGet, args)
}

func (o *comObject) put(name string, v variant) error {
	res, err := o.invoke(name, dispatchPut, []variant{v})
	res.clear()
	return err
}

func (o *comObject) text(name string, args ...variant) (string, error) {
	v, err := o.get(name, args...)
	if err != nil {
		return "", err
	}
	return v.text(), nil
}

func (o *comObject) number(name string, args ...variant) (int32, error) {
	v, err := o.get(name, args...)
	if err != nil {
		return 0, err
	}
	return v.number(), nil
}

func (o *comObject) boolean(name string) (bool, error) {
	v, err := o.get(name)
	if err != nil {
		return false, err
	}
	return v.boolean(), nil
}

func (o *comObject) child(name string, args ...variant) (*comObject, error) {
	v, err := o.get(name, args...)
	if err != nil {
		return nil, err
	}
	obj := v.object()
	if obj == nil || !obj.valid() {
		return nil, fmt.Errorf("wordint: %s 不是对象", name)
	}
	return obj, nil
}

func (o *comObject) item(index int) (*comObject, error) {
	return o.child("Item", vInt(int32(index)))
}

func (o *comObject) count() (int32, error) {
	return o.number("Count")
}

type comThread struct {
	ch chan func()
}

func coInitialize() error {
	hr, _, _ := procCoInitializeEx.Call(0, coinitApartmentThreaded)
	switch uint32(hr) {
	case hresultOK, hresultFalse:
		return nil
	case rpcEChangedMode:
		return fmt.Errorf("wordint: 当前线程已经用别的模式初始化过 COM")
	}
	return &comError{op: "初始化 COM", hr: uint32(hr)}
}

func newCOMThread() (*comThread, error) {
	t := &comThread{ch: make(chan func())}
	ready := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		if err := coInitialize(); err != nil {
			ready <- err
			return
		}
		ready <- nil
		for fn := range t.ch {
			fn()
		}
		procCoUninitialize.Call()
	}()
	if err := <-ready; err != nil {
		return nil, err
	}
	return t, nil
}

func (t *comThread) do(fn func() error) (err error) {
	done := make(chan error, 1)
	t.ch <- func() {
		defer func() {
			if r := recover(); r != nil {
				done <- fmt.Errorf("wordint: %v", r)
			}
		}()
		done <- fn()
	}
	return <-done
}

func comAttach(progID string) (*comObject, error) {
	pid, err := syscall.UTF16PtrFromString(progID)
	if err != nil {
		return nil, err
	}
	var clsid guid
	hr, _, _ := procCLSIDFromProgID.Call(uintptr(unsafe.Pointer(pid)), uintptr(unsafe.Pointer(&clsid)))
	if comFailed(hr) {
		if uint32(hr) == regdbEClassNotRegistered || uint32(hr) == coEClassString {
			return nil, errComClassNotRegistered
		}
		return nil, &comError{op: "查找 " + progID, hr: uint32(hr)}
	}
	var unk uintptr
	hr, _, _ = procGetActiveObject.Call(uintptr(unsafe.Pointer(&clsid)), 0, uintptr(unsafe.Pointer(&unk)))
	if comFailed(hr) {
		if uint32(hr) == mkEUnavailable {
			return nil, ErrWordNotRunning
		}
		return nil, &comError{op: "连接 " + progID, hr: uint32(hr)}
	}
	u := (*iUnknownObj)(uintptrPointer(unk))
	if u == nil || u.vtbl == nil {
		return nil, &comError{op: "连接 " + progID, hr: mkEUnavailable}
	}
	var disp uintptr
	hr, _, _ = syscall.SyscallN(u.vtbl.queryInterface, unk, uintptr(unsafe.Pointer(&iidDispatch)), uintptr(unsafe.Pointer(&disp)))
	syscall.SyscallN(u.vtbl.release, unk)
	if comFailed(hr) || disp == 0 {
		if uint32(hr) == eAccessDenied {
			return nil, ErrAutomationDenied
		}
		return nil, &comError{op: "查询 " + progID + " 的界面", hr: uint32(hr)}
	}
	return &comObject{p: (*iDispatchObj)(uintptrPointer(disp))}, nil
}

func comAlert(text string, icon, buttons int) (int, error) {
	const (
		mbOK       = 0x0
		mbOKCancel = 0x1
		mbYesNo    = 0x4
		mbYesNoCan = 0x3
		idOK       = 1
		idCancel   = 2
		idYes      = 6
		idNo       = 7
		mbSystem   = 0x1000
	)
	flags := uintptr(mbSystem)
	switch icon {
	case DialogIconStop:
		flags |= 0x10
	case DialogIconWarning:
		flags |= 0x40
	case DialogIconCaution:
		flags |= 0x30
	}
	switch buttons {
	case DialogButtonsOK:
		flags |= mbOK
	case DialogButtonsOKCancel:
		flags |= mbOKCancel
	case DialogButtonsYesNo:
		flags |= mbYesNo
	case DialogButtonsYesNoCancel:
		flags |= mbYesNoCan
	}
	p, err := syscall.UTF16PtrFromString(text)
	if err != nil {
		return 0, err
	}
	ret, _, _ := procMessageBoxW.Call(0, uintptr(unsafe.Pointer(p)), 0, flags)
	runtime.KeepAlive(p)
	switch buttons {
	case DialogButtonsOK:
		return 0, nil
	case DialogButtonsOKCancel:
		if int32(ret) == idOK {
			return 0, nil
		}
		return 1, nil
	case DialogButtonsYesNo:
		if int32(ret) == idYes {
			return 0, nil
		}
		return 1, nil
	case DialogButtonsYesNoCancel:
		switch int32(ret) {
		case idYes:
			return 0, nil
		case idNo:
			return 1, nil
		}
		return 2, nil
	}
	return 0, nil
}

func (o *comObject) real(name string, args ...variant) (float64, error) {
	v, err := o.get(name, args...)
	if err != nil {
		return 0, err
	}
	return v.float(), nil
}

func (o *comObject) callObj(name string, args ...variant) (*comObject, error) {
	v, err := o.call(name, args...)
	if err != nil {
		return nil, err
	}
	obj := v.object()
	if obj == nil || !obj.valid() {
		return nil, fmt.Errorf("wordint: %s 没有返回对象", name)
	}
	return obj, nil
}

func (o *comObject) call0(name string, args ...variant) error {
	res, err := o.call(name, args...)
	res.clear()
	return err
}

func winWindowExists(class string) bool {
	p, err := syscall.UTF16PtrFromString(class)
	if err != nil {
		return false
	}
	ret, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(p)), 0)
	runtime.KeepAlive(p)
	return ret != 0
}

func comAttachAny(progIDs []string) (*comObject, error) {
	var last error
	for _, progID := range progIDs {
		obj, err := comAttach(progID)
		if err == nil {
			return obj, nil
		}
		if !errors.Is(err, errComClassNotRegistered) && !errors.Is(err, ErrWordNotRunning) {
			return nil, err
		}
		last = err
	}
	if winWindowExists("OpusApp") {
		return nil, ErrArchMismatch
	}
	if errors.Is(last, errComClassNotRegistered) {
		return nil, ErrWordNotInstalled
	}
	return nil, last
}

func comOpenError(err error) error {
	var ce *comError
	if !errors.As(err, &ce) {
		return err
	}
	switch ce.hr {
	case mkEUnavailable:
		return ErrWordNotRunning
	case eAccessDenied:
		return ErrAutomationDenied
	case regdbEClassNotRegistered:
		return ErrWordNotInstalled
	}
	return err
}
