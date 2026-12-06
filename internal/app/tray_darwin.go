//go:build darwin

package app

import (
	"fmt"
	"reflect"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

// NSStatusItemBehaviorRemovalAllowed (AppKit/NSStatusItem.h, macOS 10.12+).
// Allows Command-dragging the status item out of the menu bar to hide it
// without terminating the application.
const nsStatusItemBehaviorRemovalAllowed uintptr = 1 << 1

var (
	trayObjcOnce        sync.Once
	trayObjcErr         error
	trayMsgSend         uintptr
	trayPoolPush        uintptr
	trayPoolPop         uintptr
	trayVisibleObserver objc.ID

	traySelMu    sync.RWMutex
	traySelCache = map[string]objc.SEL{}

	trayVisibleMu       sync.Mutex
	trayVisibleHandlers = map[objc.ID]func(bool){}
)

func initTrayObjc() error {
	trayObjcOnce.Do(func() {
		objcLib, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_GLOBAL|purego.RTLD_NOW)
		if err != nil {
			trayObjcErr = fmt.Errorf("tray objc: %w", err)
			return
		}
		if _, err := purego.Dlopen("/System/Library/Frameworks/Foundation.framework/Foundation", purego.RTLD_GLOBAL|purego.RTLD_NOW); err != nil {
			trayObjcErr = fmt.Errorf("tray foundation: %w", err)
			return
		}
		if _, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_GLOBAL|purego.RTLD_NOW); err != nil {
			trayObjcErr = fmt.Errorf("tray appkit: %w", err)
			return
		}
		if trayMsgSend, err = purego.Dlsym(objcLib, "objc_msgSend"); err != nil {
			trayObjcErr = fmt.Errorf("tray objc_msgSend: %w", err)
			return
		}
		if trayPoolPush, err = purego.Dlsym(objcLib, "objc_autoreleasePoolPush"); err != nil {
			trayObjcErr = fmt.Errorf("tray autoreleasePoolPush: %w", err)
			return
		}
		if trayPoolPop, err = purego.Dlsym(objcLib, "objc_autoreleasePoolPop"); err != nil {
			trayObjcErr = fmt.Errorf("tray autoreleasePoolPop: %w", err)
			return
		}
		cls := objc.GetClass("GoteroTrayVisibleObserver")
		if cls == 0 {
			cls, err = objc.RegisterClass(
				"GoteroTrayVisibleObserver",
				objc.GetClass("NSObject"),
				nil,
				nil,
				[]objc.MethodDef{
					{
						Cmd: traySelector("observeValueForKeyPath:ofObject:change:context:"),
						Fn: func(self objc.ID, _ objc.SEL, keyPath, object, change objc.ID, ctx uintptr) {
							trayVisibleMu.Lock()
							fn := trayVisibleHandlers[object]
							trayVisibleMu.Unlock()
							if fn != nil {
								fn(statusItemVisible(object))
							}
						},
					},
				},
			)
			if err != nil {
				trayObjcErr = fmt.Errorf("tray observer class: %w", err)
				return
			}
		}
		trayVisibleObserver = traySend(traySend(objc.ID(cls), "alloc"), "init")
	})
	return trayObjcErr
}

func traySelector(name string) objc.SEL {
	traySelMu.RLock()
	s, ok := traySelCache[name]
	traySelMu.RUnlock()
	if ok {
		return s
	}
	s = objc.RegisterName(name)
	traySelMu.Lock()
	traySelCache[name] = s
	traySelMu.Unlock()
	return s
}

func trayWithPool(fn func()) {
	pool, _, _ := purego.SyscallN(trayPoolPush)
	defer purego.SyscallN(trayPoolPop, pool)
	fn()
}

func traySend(obj objc.ID, name string, args ...uintptr) objc.ID {
	var a [8]uintptr
	a[0] = uintptr(obj)
	a[1] = uintptr(traySelector(name))
	n := copy(a[2:], args)
	r, _, _ := purego.SyscallN(trayMsgSend, a[:n+2]...)
	return objc.ID(r)
}

func traySendBool(obj objc.ID, name string, args ...uintptr) bool {
	return byte(traySend(obj, name, args...)) != 0
}

func trayRespondsTo(obj objc.ID, name string) bool {
	return obj != 0 && traySendBool(obj, "respondsToSelector:", uintptr(traySelector(name)))
}

func trayNSString(s string) objc.ID {
	b := append([]byte(s), 0)
	str := traySend(objc.ID(objc.GetClass("NSString")), "stringWithUTF8String:", uintptr(unsafe.Pointer(&b[0])))
	runtime.KeepAlive(b)
	return str
}

func nativeStatusItem(t *mygo.Tray) objc.ID {
	if t == nil || initTrayObjc() != nil {
		return 0
	}
	rv := reflect.ValueOf(t).Elem().FieldByName("native")
	if !rv.IsValid() || rv.Kind() != reflect.Interface || rv.IsNil() {
		return 0
	}
	nv := rv.Elem()
	if nv.Kind() != reflect.Pointer || nv.IsNil() {
		return 0
	}
	sv := nv.Elem()
	if sv.Kind() != reflect.Struct {
		return 0
	}
	iv := sv.FieldByName("item")
	if !iv.IsValid() || iv.Kind() != reflect.Uintptr {
		return 0
	}
	item := objc.ID(iv.Uint())
	if item == 0 {
		return 0
	}
	cls := objc.GetClass("NSStatusItem")
	if cls == 0 || !traySendBool(item, "isKindOfClass:", uintptr(cls)) {
		return 0
	}
	return item
}

func configureStatusItem(item objc.ID, onVisibilityChange func(visible bool)) func() {
	if item == 0 || initTrayObjc() != nil {
		return nil
	}
	var detach func()
	trayWithPool(func() {
		if trayRespondsTo(item, "behavior") && trayRespondsTo(item, "setBehavior:") {
			cur := uintptr(traySend(item, "behavior"))
			traySend(item, "setBehavior:", cur|nsStatusItemBehaviorRemovalAllowed)
		}
		if trayRespondsTo(item, "setVisible:") {
			traySend(item, "setVisible:", 1)
		}
		if onVisibilityChange != nil && trayVisibleObserver != 0 {
			trayVisibleMu.Lock()
			trayVisibleHandlers[item] = onVisibilityChange
			trayVisibleMu.Unlock()
			traySend(item, "addObserver:forKeyPath:options:context:",
				uintptr(trayVisibleObserver),
				uintptr(trayNSString("visible")),
				0, 0)
			var once sync.Once
			detach = func() {
				once.Do(func() {
					trayVisibleMu.Lock()
					delete(trayVisibleHandlers, item)
					trayVisibleMu.Unlock()
					trayWithPool(func() {
						traySend(item, "removeObserver:forKeyPath:",
							uintptr(trayVisibleObserver),
							uintptr(trayNSString("visible")))
					})
				})
			}
		}
	})
	return detach
}

func statusItemBehavior(item objc.ID) uintptr {
	if item == 0 || initTrayObjc() != nil || !trayRespondsTo(item, "behavior") {
		return 0
	}
	return uintptr(traySend(item, "behavior"))
}

func statusItemVisible(item objc.ID) bool {
	if item == 0 || initTrayObjc() != nil || !trayRespondsTo(item, "isVisible") {
		return false
	}
	return traySendBool(item, "isVisible")
}

func setStatusItemVisible(item objc.ID, visible bool) bool {
	if item == 0 || initTrayObjc() != nil || !trayRespondsTo(item, "setVisible:") {
		return false
	}
	var v uintptr
	if visible {
		v = 1
	}
	trayWithPool(func() {
		traySend(item, "setVisible:", v)
	})
	return true
}

func platformConfigureTray(t *mygo.Tray, onVisibilityChange func(visible bool)) func() {
	return configureStatusItem(nativeStatusItem(t), onVisibilityChange)
}

func platformTrayVisible(t *mygo.Tray) bool {
	if t == nil {
		return false
	}
	item := nativeStatusItem(t)
	if item == 0 {
		return true
	}
	return statusItemVisible(item)
}

func platformSetTrayVisible(t *mygo.Tray, visible bool) bool {
	return setStatusItemVisible(nativeStatusItem(t), visible)
}
