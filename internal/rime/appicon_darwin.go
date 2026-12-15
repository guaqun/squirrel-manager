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
		wsCls := objc.GetClass("NSWorkspace")
		fmCls := objc.GetClass("NSFileManager")
		bmpCls := objc.GetClass("NSBitmapImageRep")
		if wsCls == 0 || bmpCls == 0 {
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

		// App icon via NSWorkspace.iconForFile: -> TIFFRepresentation -> NSBitmapImageRep -> PNG
		nsImg := ws.Send(objc.RegisterName("iconForFile:"), pathObj)
		if nsImg == 0 {
			return
		}
		tiffData := nsImg.Send(objc.RegisterName("TIFFRepresentation"))
		if tiffData == 0 {
			return
		}

		// Pick the sharpest representation around 64..256 px (crisp on Retina without huge memory)
		repsArr := objc.ID(bmpCls).Send(objc.RegisterName("imageRepsWithData:"), tiffData)
		var bestRep objc.ID
		if repsArr != 0 {
			cnt := cfArrayGetCount(uintptr(repsArr))
			bestScore := -1
			for i := 0; i < cnt; i++ {
				rep := objc.ID(cfArrayGetValueAt(uintptr(repsArr), i))
				if rep == 0 {
					continue
				}
				w := int(rep.Send(objc.RegisterName("pixelsWide")))
				score := 0
				switch {
				case w == 128:
					score = 100
				case w == 64:
					score = 95
				case w == 256:
					score = 85
				case w > 64 && w < 256:
					score = 80
				case w > 256:
					score = 60
				case w > 0:
					score = w
				}
				if score > bestScore {
					bestScore = score
					bestRep = rep
				}
			}
		}
		if bestRep == 0 {
			bestRep = objc.ID(bmpCls).Send(objc.RegisterName("imageRepWithData:"), tiffData)
		}
		if bestRep == 0 {
			return
		}

		// NSBitmapImageFileTypePNG = 4
		pngData := bestRep.Send(objc.RegisterName("representationUsingType:properties:"), uintptr(4), objc.ID(0))
		if pngData == 0 {
			return
		}
		length := int(pngData.Send(objc.RegisterName("length")))
		if length <= 0 || length > 2*1024*1024 {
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
