//go:build darwin

package rime

import (
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

type nsPoint struct{ X, Y float64 }
type nsSize struct{ Width, Height float64 }
type nsRect struct {
	Origin nsPoint
	Size   nsSize
}

// ResolvedAppMeta holds macOS-resolved display name, bundle path, and PNG icon bytes for a Bundle ID.
type ResolvedAppMeta struct {
	BundleID string
	Name     string
	AppPath  string
	IconPNG  []byte
}

var (
	appMetaMu    sync.RWMutex
	appMetaCache = map[string]ResolvedAppMeta{}
)

// ResolveAppMeta looks up the installed macOS application for bundleID via NSWorkspace,
// returning its localized display name and PNG icon bytes (cached in memory).
func ResolveAppMeta(bundleID string) ResolvedAppMeta {
	bid := strings.TrimSpace(bundleID)
	if bid == "" {
		return ResolvedAppMeta{}
	}
	appMetaMu.RLock()
	if cached, ok := appMetaCache[bid]; ok {
		appMetaMu.RUnlock()
		return cached
	}
	appMetaMu.RUnlock()

	meta := resolveAppMetaDarwin(bid)

	appMetaMu.Lock()
	appMetaCache[bid] = meta
	appMetaMu.Unlock()
	return meta
}

func resolveAppMetaDarwin(bundleID string) ResolvedAppMeta {
	res := ResolvedAppMeta{BundleID: bundleID}
	if err := initDarwinFrameworks(); err != nil {
		return res
	}
	_, _ = purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_LAZY|purego.RTLD_GLOBAL)

	_ = runOnMainWithTimeout(2*time.Second, func() {
		poolCls := objc.GetClass("NSAutoreleasePool")
		var pool objc.ID
		if poolCls != 0 {
			pool = objc.ID(poolCls).Send(objc.RegisterName("new"))
		}
		if pool != 0 {
			defer pool.Send(objc.RegisterName("drain"))
		}

		wsCls := objc.GetClass("NSWorkspace")
		fmCls := objc.GetClass("NSFileManager")
		bmpCls := objc.GetClass("NSBitmapImageRep")
		gcCls := objc.GetClass("NSGraphicsContext")
		if wsCls == 0 || bmpCls == 0 || gcCls == 0 {
			return
		}
		ws := objc.ID(wsCls).Send(objc.RegisterName("sharedWorkspace"))
		if ws == 0 {
			return
		}
		cfBID := goStringToCF(bundleID)
		if cfBID == 0 {
			return
		}
		defer cfReleaseFn(cfBID)

		appURL := ws.Send(objc.RegisterName("URLForApplicationWithBundleIdentifier:"), objc.ID(cfBID))
		if appURL == 0 {
			return
		}
		pathObj := appURL.Send(objc.RegisterName("path"))
		if pathObj == 0 {
			return
		}
		appPath := strings.TrimSpace(cfStringToGo(uintptr(pathObj)))
		if appPath == "" {
			return
		}
		res.AppPath = appPath

		// Localized display name via NSFileManager.displayNameAtPath:
		if fmCls != 0 {
			fm := objc.ID(fmCls).Send(objc.RegisterName("defaultManager"))
			if fm != 0 {
				dn := fm.Send(objc.RegisterName("displayNameAtPath:"), pathObj)
				if dn != 0 {
					name := strings.TrimSuffix(strings.TrimSpace(cfStringToGo(uintptr(dn))), ".app")
					if name != "" {
						res.Name = name
					}
				}
			}
		}
		if res.Name == "" {
			res.Name = strings.TrimSuffix(filepath.Base(appPath), ".app")
		}

		// Draw NSWorkspace icon directly into a 64x64 RGBA NSBitmapImageRep (16 KB) instead of
		// calling TIFFRepresentation (which rasterizes huge 1024x1024/2048x2048 bitmaps).
		nsImg := ws.Send(objc.RegisterName("iconForFile:"), pathObj)
		if nsImg == 0 {
			return
		}

		const iconPx = 64
		cfColorSpace := goStringToCF("NSCalibratedRGBColorSpace")
		if cfColorSpace == 0 {
			return
		}
		defer cfReleaseFn(cfColorSpace)

		rep := objc.ID(bmpCls).Send(objc.RegisterName("alloc"))
		if rep == 0 {
			return
		}
		rep = rep.Send(
			objc.RegisterName("initWithBitmapDataPlanes:pixelsWide:pixelsHigh:bitsPerSample:samplesPerPixel:hasAlpha:isPlanar:colorSpaceName:bytesPerRow:bitsPerPixel:"),
			uintptr(0),
			uintptr(iconPx),
			uintptr(iconPx),
			uintptr(8),
			uintptr(4),
			true,
			false,
			objc.ID(cfColorSpace),
			uintptr(iconPx*4),
			uintptr(32),
		)
		if rep == 0 {
			return
		}
		defer rep.Send(objc.RegisterName("release"))

		ctx := objc.ID(gcCls).Send(objc.RegisterName("graphicsContextWithBitmapImageRep:"), rep)
		if ctx == 0 {
			return
		}
		objc.ID(gcCls).Send(objc.RegisterName("saveGraphicsState"))
		objc.ID(gcCls).Send(objc.RegisterName("setCurrentContext:"), ctx)
		dstRect := nsRect{Origin: nsPoint{0, 0}, Size: nsSize{iconPx, iconPx}}
		// NSCompositingOperationSourceOver = 2
		nsImg.Send(objc.RegisterName("drawInRect:fromRect:operation:fraction:"), dstRect, nsRect{}, uintptr(2), float64(1.0))
		objc.ID(gcCls).Send(objc.RegisterName("restoreGraphicsState"))

		// NSBitmapImageFileTypePNG = 4
		pngData := rep.Send(objc.RegisterName("representationUsingType:properties:"), uintptr(4), objc.ID(0))
		if pngData == 0 {
			return
		}
		length := int(pngData.Send(objc.RegisterName("length")))
		if length <= 0 || length > 512*1024 {
			return
		}
		bytesPtr := uintptr(pngData.Send(objc.RegisterName("bytes")))
		if bytesPtr == 0 {
			return
		}
		src := unsafe.Slice((*byte)(*(*unsafe.Pointer)(unsafe.Pointer(&bytesPtr))), length)
		out := make([]byte, length)
		copy(out, src)
		res.IconPNG = out
	})
	return res
}
