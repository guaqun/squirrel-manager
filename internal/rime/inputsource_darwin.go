//go:build darwin

package rime

import (
	"fmt"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

var (
	darwinOnce sync.Once
	darwinErr  error

	// CoreFoundation
	cfStrCreate        func(alloc uintptr, cStr *byte, encoding uint32) uintptr
	cfStrGetCString    func(theString uintptr, buffer *byte, bufferSize int, encoding uint32) bool
	cfDictCreate       func(alloc uintptr, keys *uintptr, vals *uintptr, num int, keyCB uintptr, valCB uintptr) uintptr
	cfArrayGetCount    func(arr uintptr) int
	cfArrayGetValueAt  func(arr uintptr, idx int) uintptr
	cfReleaseFn        func(cf uintptr)
	cfNotifGetDist     func() uintptr
	cfNotifPost        func(center uintptr, name uintptr, object uintptr, userInfo uintptr, deliverImmediately bool)
	kCFAllocDefault    uintptr
	kCFBoolTrue        uintptr
	kCFDictKeyCB       uintptr
	kCFDictValCB       uintptr

	// Carbon TIS
	tisCreateList     func(properties uintptr, includeAllInstalled bool) uintptr
	tisCopyCurrent    func() uintptr
	tisSelectSource   func(source uintptr) int32
	tisGetProperty    func(source uintptr, propKey uintptr) uintptr
	kTISPropIsEnabled uintptr
	kTISPropSourceID  uintptr

	// libSystem (main thread check & GCD main queue)
	pthreadMainNP   func() int32
	dispatchAsyncF  func(queue uintptr, ctx uintptr, work uintptr)
	dispatchMainQ   uintptr
	mainDispatchMu  sync.Mutex
	mainDispatchSeq uintptr
	mainDispatchMap = map[uintptr]*mainDispatchTask{}
	mainDispatchCB  uintptr
)

type mainDispatchTask struct {
	fn func()
	ch chan struct{}
}

const kCFStrEncUTF8 uint32 = 0x08000100

func loadPtrSym(handle uintptr, name string) (uintptr, error) {
	sym, err := purego.Dlsym(handle, name)
	if err != nil {
		return 0, err
	}
	return *(*uintptr)(*(*unsafe.Pointer)(unsafe.Pointer(&sym))), nil
}

func initDarwinFrameworks() error {
	darwinOnce.Do(func() {
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			darwinErr = fmt.Errorf("dlopen CoreFoundation: %w", err)
			return
		}
		carbon, err := purego.Dlopen("/System/Library/Frameworks/Carbon.framework/Carbon", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			darwinErr = fmt.Errorf("dlopen Carbon: %w", err)
			return
		}
		_, _ = purego.Dlopen("/System/Library/Frameworks/Foundation.framework/Foundation", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		libSys, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			darwinErr = fmt.Errorf("dlopen libSystem: %w", err)
			return
		}

		purego.RegisterLibFunc(&cfStrCreate, cf, "CFStringCreateWithCString")
		purego.RegisterLibFunc(&cfStrGetCString, cf, "CFStringGetCString")
		purego.RegisterLibFunc(&cfDictCreate, cf, "CFDictionaryCreate")
		purego.RegisterLibFunc(&cfArrayGetCount, cf, "CFArrayGetCount")
		purego.RegisterLibFunc(&cfArrayGetValueAt, cf, "CFArrayGetValueAtIndex")
		purego.RegisterLibFunc(&cfReleaseFn, cf, "CFRelease")
		purego.RegisterLibFunc(&cfNotifGetDist, cf, "CFNotificationCenterGetDistributedCenter")
		purego.RegisterLibFunc(&cfNotifPost, cf, "CFNotificationCenterPostNotification")

		if kCFAllocDefault, err = loadPtrSym(cf, "kCFAllocatorDefault"); err != nil {
			darwinErr = err
			return
		}
		if kCFBoolTrue, err = loadPtrSym(cf, "kCFBooleanTrue"); err != nil {
			darwinErr = err
			return
		}
		if kCFDictKeyCB, err = purego.Dlsym(cf, "kCFTypeDictionaryKeyCallBacks"); err != nil {
			darwinErr = err
			return
		}
		if kCFDictValCB, err = purego.Dlsym(cf, "kCFTypeDictionaryValueCallBacks"); err != nil {
			darwinErr = err
			return
		}

		purego.RegisterLibFunc(&tisCreateList, carbon, "TISCreateInputSourceList")
		purego.RegisterLibFunc(&tisCopyCurrent, carbon, "TISCopyCurrentKeyboardInputSource")
		purego.RegisterLibFunc(&tisSelectSource, carbon, "TISSelectInputSource")
		purego.RegisterLibFunc(&tisGetProperty, carbon, "TISGetInputSourceProperty")

		if kTISPropIsEnabled, err = loadPtrSym(carbon, "kTISPropertyInputSourceIsEnabled"); err != nil {
			darwinErr = err
			return
		}
		if kTISPropSourceID, err = loadPtrSym(carbon, "kTISPropertyInputSourceID"); err != nil {
			darwinErr = err
			return
		}

		purego.RegisterLibFunc(&pthreadMainNP, libSys, "pthread_main_np")
		purego.RegisterLibFunc(&dispatchAsyncF, libSys, "dispatch_async_f")
		if dispatchMainQ, err = purego.Dlsym(libSys, "_dispatch_main_q"); err != nil {
			darwinErr = err
			return
		}

		mainDispatchCB = purego.NewCallback(func(ctx uintptr) uintptr {
			mainDispatchMu.Lock()
			task := mainDispatchMap[ctx]
			delete(mainDispatchMap, ctx)
			mainDispatchMu.Unlock()
			if task != nil {
				if task.fn != nil {
					task.fn()
				}
				close(task.ch)
			}
			return 0
		})
	})
	return darwinErr
}

func runOnMainWithTimeout(timeout time.Duration, fn func()) bool {
	if err := initDarwinFrameworks(); err != nil {
		return false
	}
	if pthreadMainNP() != 0 {
		fn()
		return true
	}
	ch := make(chan struct{})
	mainDispatchMu.Lock()
	mainDispatchSeq++
	id := mainDispatchSeq
	mainDispatchMap[id] = &mainDispatchTask{fn: fn, ch: ch}
	mainDispatchMu.Unlock()

	dispatchAsyncF(dispatchMainQ, id, mainDispatchCB)

	select {
	case <-ch:
		return true
	case <-time.After(timeout):
		mainDispatchMu.Lock()
		delete(mainDispatchMap, id)
		mainDispatchMu.Unlock()
		return false
	}
}

func cfStringToGo(cfStr uintptr) string {
	if cfStr == 0 {
		return ""
	}
	var buf [512]byte
	if !cfStrGetCString(cfStr, &buf[0], len(buf), kCFStrEncUTF8) {
		return ""
	}
	for i, b := range buf {
		if b == 0 {
			return string(buf[:i])
		}
	}
	return ""
}

func goStringToCF(s string) uintptr {
	b := append([]byte(s), 0)
	return cfStrCreate(kCFAllocDefault, &b[0], kCFStrEncUTF8)
}

func detectInputSourceViaCarbonTIS() (InputSourceStatus, bool) {
	if err := initDarwinFrameworks(); err != nil {
		return InputSourceStatus{TISError: err.Error()}, false
	}
	var (
		total   int
		ids     []string
		curID   string
		ranOK   bool
		tisFail string
	)
	ok := runOnMainWithTimeout(2*time.Second, func() {
		keys := [1]uintptr{kTISPropIsEnabled}
		vals := [1]uintptr{kCFBoolTrue}
		filter := cfDictCreate(kCFAllocDefault, &keys[0], &vals[0], 1, kCFDictKeyCB, kCFDictValCB)
		if filter == 0 {
			tisFail = "CFDictionaryCreate returned NULL"
			return
		}
		list := tisCreateList(filter, false)
		cfReleaseFn(filter)
		if list == 0 {
			tisFail = "TISCreateInputSourceList returned NULL"
			return
		}
		defer cfReleaseFn(list)

		total = cfArrayGetCount(list)
		seen := map[string]struct{}{}
		for i := 0; i < total; i++ {
			src := cfArrayGetValueAt(list, i)
			if src == 0 {
				continue
			}
			idRef := tisGetProperty(src, kTISPropSourceID)
			id := cfStringToGo(idRef)
			if id == "" {
				continue
			}
			if strings.Contains(strings.ToLower(id), "squirrel") {
				if _, dup := seen[id]; !dup {
					seen[id] = struct{}{}
					ids = append(ids, id)
				}
			}
		}

		if cur := tisCopyCurrent(); cur != 0 {
			curID = cfStringToGo(tisGetProperty(cur, kTISPropSourceID))
			cfReleaseFn(cur)
		}
		ranOK = true
	})

	if !ok {
		return InputSourceStatus{TISError: "主线程调度 TIS 超时（2s）"}, false
	}
	if !ranOK {
		return InputSourceStatus{TISError: tisFail}, false
	}

	return InputSourceStatus{
		Checked:           true,
		Enabled:           len(ids) > 0,
		MatchedIDs:        ids,
		Source:            "carbon_tis",
		TotalEnabledCount: total,
		CurrentSourceID:   curID,
	}, true
}

// CurrentInputSourceID returns the currently active macOS keyboard input source ID (e.g. com.apple.keylayout.ABC or im.rime.inputmethod.Squirrel.Hans).
func CurrentInputSourceID() string {
	var curID string
	_ = runOnMainWithTimeout(2*time.Second, func() {
		if cur := tisCopyCurrent(); cur != 0 {
			curID = cfStringToGo(tisGetProperty(cur, kTISPropSourceID))
			cfReleaseFn(cur)
		}
	})
	return curID
}

// SelectInputSourceByID switches the active macOS input source to the first enabled source
// matching targetID (exact match first, then case-insensitive substring match).
func SelectInputSourceByID(targetID string) bool {
	if strings.TrimSpace(targetID) == "" {
		return false
	}
	lowerTarget := strings.ToLower(targetID)
	var selected bool
	_ = runOnMainWithTimeout(2*time.Second, func() {
		keys := [1]uintptr{kTISPropIsEnabled}
		vals := [1]uintptr{kCFBoolTrue}
		filter := cfDictCreate(kCFAllocDefault, &keys[0], &vals[0], 1, kCFDictKeyCB, kCFDictValCB)
		if filter == 0 {
			return
		}
		list := tisCreateList(filter, false)
		cfReleaseFn(filter)
		if list == 0 {
			return
		}
		defer cfReleaseFn(list)

		n := cfArrayGetCount(list)
		var fallbackSrc uintptr
		for i := 0; i < n; i++ {
			src := cfArrayGetValueAt(list, i)
			if src == 0 {
				continue
			}
			id := cfStringToGo(tisGetProperty(src, kTISPropSourceID))
			if id == "" {
				continue
			}
			if id == targetID {
				selected = tisSelectSource(src) == 0
				return
			}
			if fallbackSrc == 0 && strings.Contains(strings.ToLower(id), lowerTarget) {
				fallbackSrc = src
			}
		}
		if fallbackSrc != 0 {
			selected = tisSelectSource(fallbackSrc) == 0
		}
	})
	return selected
}

func postImmediateSquirrelReloadNotification() {
	if err := initDarwinFrameworks(); err != nil {
		return
	}
	center := cfNotifGetDist()
	if center == 0 {
		return
	}
	name := goStringToCF("SquirrelReloadNotification")
	defer cfReleaseFn(name)
	cfNotifPost(center, name, 0, 0, true)
}

func postImmediateSquirrelSyncNotification() {
	if err := initDarwinFrameworks(); err != nil {
		return
	}
	center := cfNotifGetDist()
	if center == 0 {
		return
	}
	name := goStringToCF("SquirrelSyncNotification")
	defer cfReleaseFn(name)
	cfNotifPost(center, name, 0, 0, true)
}

// BeginNoAppNapActivity uses NSProcessInfo.beginActivityWithOptions:reason: to prevent macOS App Nap
// from throttling timers or distributed notifications during deploy/sync. Returns a cleanup func.
func BeginNoAppNapActivity(reason string) func() {
	if err := initDarwinFrameworks(); err != nil {
		return func() {}
	}
	cls := objc.GetClass("NSProcessInfo")
	if cls == 0 {
		return func() {}
	}
	procInfo := objc.ID(cls).Send(objc.RegisterName("processInfo"))
	if procInfo == 0 {
		return func() {}
	}
	// NSActivityUserInitiatedAllowingIdleSystemSleep (0x00FFFFFF) | NSActivityLatencyCritical (0xFF00000000)
	const opts uint64 = 0x00FFFFFF | 0xFF00000000
	nsReason := objc.ID(goStringToCF(reason))
	defer cfReleaseFn(uintptr(nsReason))

	token := procInfo.Send(objc.RegisterName("beginActivityWithOptions:reason:"), opts, nsReason)
	if token == 0 {
		return func() {}
	}
	// Retain the returned activity token across background goroutine lifetime until endActivity:.
	token.Send(objc.RegisterName("retain"))
	return func() {
		procInfo.Send(objc.RegisterName("endActivity:"), token)
		token.Send(objc.RegisterName("release"))
	}
}
